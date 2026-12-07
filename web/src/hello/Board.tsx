// Hello's board screens (plan 11 §6): H0 borrows the time from this device when the box's clock is
// wrong, and H2 sets up Care's data disk on a board whose boot disk stays read-only.

import { ChevronRight, CircleAlert, Clock, HardDrive, Info, RefreshCw, TriangleAlert } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";

import { Button, Choice, Head, Note, StepItem } from "../shared/ui";
import { detectOS } from "../shared/util";
import { call, type Disk, type SetupState, type StorageJob } from "./api";

/** The box's clock is wrong: not set by network time, and more than 5 minutes from this device's. */
export function clockWrong(st: SetupState | null) {
  if (!st?.clock || st.clock.synced) return false;
  return Math.abs(st.clock.unix_ms - Date.now()) > 5 * 60 * 1000;
}

const fmtDate = (d: Date) => d.toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
const fmtTime = (d: Date) => d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
const pad = (n: number) => String(n).padStart(2, "0");
const isoDate = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const isoTime = (d: Date) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;

/** H0: "Is it 7 Dec 2026, 10:42?" */
export function ClockScreen({ state, onDone }: { state: SetupState; onDone: () => void }) {
  const [now, setNow] = useState(() => new Date());
  const [manual, setManual] = useState(false);
  const [date, setDate] = useState(() => isoDate(new Date()));
  const [time, setTime] = useState(() => isoTime(new Date()));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [reconnecting, setReconnecting] = useState(false);
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 10_000);
    return () => clearInterval(t);
  }, []);
  const device = ["android", "ios"].includes(detectOS()) ? "phone" : "computer";
  const boxTime = new Date(state.clock?.unix_ms || 0);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy) return;
    const when = manual ? new Date(`${date}T${time}`) : new Date();
    if (isNaN(when.getTime())) return setError("Enter a date and a time.");
    setBusy(true);
    setError("");
    const r = await call<{ changed: boolean }>("POST", "clock", { unix_ms: when.getTime() });
    setBusy(false);
    if (!r.ok) return setError(r.message);
    if (!r.data.changed) return onDone();
    // The box makes new certificates for the new time and restarts its web server: reload once the
    // new one answers (a device that does not trust the box yet cannot tell, so at most 2 minutes).
    setReconnecting(true);
    const until = Date.now() + 120_000;
    const wait = async () => {
      await new Promise((r) => setTimeout(r, 2000));
      const st = await call<SetupState>("GET", "state");
      if ((st.ok && !st.data.clock?.restarting) || Date.now() > until) return location.reload();
      wait();
    };
    wait();
  };

  if (reconnecting) {
    return (
      <>
        <Head title="The clock is set" desc="The box is making new certificates for the right time. This page reloads in a moment; if your browser warns again, continue as before." />
        <div className="indet" aria-hidden="true">
          <span />
        </div>
      </>
    );
  }
  return (
    <form onSubmit={submit} noValidate>
      <Head
        title={`Is it ${fmtDate(now)}, ${fmtTime(now)}?`}
        desc={`This box has no clock of its own and is not online, so it can borrow the time from this ${device}.`}
      />
      <div className="s-body">
        <Note icon={<Clock className="ic" aria-hidden="true" />}>
          The box’s clock says <strong>{`${fmtDate(boxTime)}, ${fmtTime(boxTime)}`}</strong>. Care needs the right date for records and for
          safe connections.
        </Note>
        <details className="disclose" open={manual} onToggle={(e) => setManual((e.target as HTMLDetailsElement).open)}>
          <summary>
            <ChevronRight className="ic chev" aria-hidden="true" />
            No, I’ll set it myself
          </summary>
          <div className="disclose-body grid2 keep">
            <div className="field">
              <label className="label" htmlFor="clock-date">
                Date
              </label>
              <input id="clock-date" className="input" type="date" value={date} onChange={(e) => setDate(e.target.value)} />
            </div>
            <div className="field">
              <label className="label" htmlFor="clock-time">
                Time
              </label>
              <input id="clock-time" className="input" type="time" value={time} onChange={(e) => setTime(e.target.value)} />
            </div>
          </div>
        </details>
      </div>
      {error && (
        <p className="err" role="alert" style={{ marginTop: 16 }}>
          <CircleAlert className="ic" aria-hidden="true" />
          <span>{error}</span>
        </p>
      )}
      <div className="s-actions">
        <span className="spacer" />
        <button type="submit" className="btn btn-primary" disabled={busy} aria-busy={busy || undefined}>
          {manual ? "Use the time above" : "Yes, use this time"}
        </button>
      </div>
    </form>
  );
}

/** Disk sizes as disks are sold: 256 GB, 1 TB. */
export function diskSize(bytes: number) {
  if (bytes >= 1e12) return `${(bytes / 1e12).toFixed(bytes >= 1e13 ? 0 : 1).replace(/\.0$/, "")} TB`;
  return `${Math.round(bytes / 1e9)} GB`;
}

const KIND: Record<string, string> = { usb: "USB disk", nvme: "NVMe disk", sata: "SATA disk", ata: "SATA disk" };

const DISK_STEP: Record<string, string> = { erase: "Erasing the disk", copy: "Setting it up for Care", restart: "Restarting the box" };

/** H2: "Where should Care keep its data?" */
export function DiskScreen({ state, onDone, onBack, actions }: { state: SetupState; onDone: () => void; onBack: () => void; actions: (p: { busy: boolean; error?: string; next: string; destructive?: boolean; onBack?: () => void }) => ReactNode }) {
  const [disks, setDisks] = useState<Disk[] | null>(null);
  const [selected, setSelected] = useState("");
  const [erase, setErase] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [looking, setLooking] = useState(false);
  const [job, setJob] = useState<StorageJob | null>(state.storage || null);
  const [lost, setLost] = useState(false);
  const doneRef = useRef(false);

  const look = useCallback(async () => {
    setLooking(true);
    const r = await call<Disk[]>("GET", "disks");
    setLooking(false);
    if (!r.ok) return setErrors({ _: r.message });
    setDisks(r.data);
    setSelected((cur) => (r.data.some((d) => d.id === cur) ? cur : r.data[0]?.id || ""));
  }, []);
  useEffect(() => {
    if (!job) look();
  }, [job, look]);

  // While the disk is set up, and while the box restarts: watch until Care has its disk.
  useEffect(() => {
    if (!job || job.error) return;
    let stop = false;
    const poll = async () => {
      const r = await call<SetupState>("GET", "state");
      if (stop) return;
      if (!r.ok) {
        setLost(true); // the box is restarting
      } else {
        setLost(false);
        if (r.data.board?.disk === "ok" && !doneRef.current) {
          doneRef.current = true;
          // A restarted box has forgotten who held Hello: hold it again.
          await call("POST", "claim", {});
          return onDone();
        }
        if (r.data.storage) setJob(r.data.storage);
      }
      setTimeout(poll, 2000);
    };
    poll();
    return () => {
      stop = true;
    };
  }, [job, onDone]);

  const disk = disks?.find((d) => d.id === selected);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !disk) return;
    if (!erase) return setErrors({ "disk.erase": "Tick the box to confirm that you want to erase this disk." });
    setBusy(true);
    const r = await call("POST", "storage", { disk_id: disk.id, erase: true });
    setBusy(false);
    if (!r.ok) return setErrors(Object.keys(r.fields).length ? r.fields : { _: r.message });
    setJob({ disk: disk.id, steps: [{ id: "erase", state: "running" }, { id: "copy", state: "pending" }, { id: "restart", state: "pending" }] });
  };

  if (job) {
    const restarting = lost || job.steps.some((s) => s.id === "restart" && s.state !== "pending");
    return (
      <>
        <Head
          title={job.error ? "The disk could not be set up" : restarting ? "Restarting the box…" : `Preparing ${disk?.model || "the disk"}…`}
          desc={
            job.error
              ? "Care’s settings stay where they were. Check that the disk is plugged in, then try again."
              : restarting
                ? "From now on Care keeps its data on this disk. The box restarts to finish; this page carries on by itself in a minute or two."
                : "This takes a moment. Please keep the disk plugged in."
          }
        />
        <div className="s-body">
          <ol className="plist" aria-live="polite">
            {job.steps.map((s) => (
              <StepItem key={s.id} label={DISK_STEP[s.id] || s.id} state={lost && s.id === "restart" ? "running" : s.state} />
            ))}
          </ol>
          {job.error && (
            <div className="alert" role="alert">
              <CircleAlert className="ic" aria-hidden="true" />
              <div>
                <p className="alert-t">{job.error}</p>
                <Button size="sm" onClick={() => setJob(null)}>
                  <RefreshCw className="ic" aria-hidden="true" />
                  Try again
                </Button>
              </div>
            </div>
          )}
        </div>
      </>
    );
  }

  return (
    <form onSubmit={submit} noValidate>
      <Head title="Where should Care keep its data?" desc="Patient records live on a disk plugged into this box. Choose the disk to use." />
      <div className="s-body">
        {disks && disks.length === 0 ? (
          <Note icon={<HardDrive className="ic" aria-hidden="true" />}>
            No disk is plugged in. Plug a USB SSD into the box, then look again. Use an SSD with its own power supply, or a powered USB hub: the
            box’s USB port may not power a disk by itself.
          </Note>
        ) : (
          <fieldset className="fs">
            <legend className="sr-only">Disks</legend>
            <div className="choices">
              {(disks || []).map((d) => (
                <Choice
                  key={d.id}
                  name="disk"
                  value={d.id}
                  checked={selected === d.id}
                  onChange={(v) => {
                    setSelected(v);
                    setErase(false);
                  }}
                  icon={<HardDrive className="ic" aria-hidden="true" />}
                  title={
                    <>
                      {d.model}
                      <span className="sep">·</span>
                      {diskSize(d.size_bytes)}
                    </>
                  }
                  sub={
                    <>
                      {`${KIND[d.transport] || "Disk"} · ${d.has_partitions ? "Has files on it" : "Empty"}`}
                      {d.small && (
                        <span className="badge badge-warn">
                          <TriangleAlert className="ic" aria-hidden="true" />
                          Under 32 GB
                        </span>
                      )}
                    </>
                  }
                />
              ))}
            </div>
          </fieldset>
        )}
        <div className="row-between">
          <p className="hint">Don’t see your disk? Plug it in, then look again.</p>
          <Button variant="ghost" size="sm" busy={looking} onClick={look}>
            <RefreshCw className="ic" aria-hidden="true" />
            Look again
          </Button>
        </div>
        {disk && (
          <div className="danger-box">
            <div className="field">
              <label className="check">
                <input
                  type="checkbox"
                  checked={erase}
                  aria-describedby="disk-erase-hint disk-erase-err"
                  aria-invalid={errors["disk.erase"] ? true : undefined}
                  onChange={(e) => {
                    setErase(e.target.checked);
                    setErrors({});
                  }}
                />
                <span>
                  Erase{" "}
                  <strong>
                    {disk.model} ({diskSize(disk.size_bytes)})
                  </strong>
                </span>
              </label>
              <p className="hint" id="disk-erase-hint">
                Everything on this disk will be deleted. This cannot be undone.
                {disk.small && " This disk is small, so Care may run out of room; 32 GB or more is better."}
              </p>
              {errors["disk.erase"] && (
                <p className="err" id="disk-erase-err">
                  <CircleAlert className="ic" aria-hidden="true" />
                  <span>{errors["disk.erase"]}</span>
                </p>
              )}
            </div>
          </div>
        )}
        <Note icon={<Info className="ic" aria-hidden="true" />}>Keep this disk plugged in: Care does not start without it.</Note>
      </div>
      {actions({ busy, error: errors._, next: "Erase and continue", destructive: true, onBack })}
    </form>
  );
}
