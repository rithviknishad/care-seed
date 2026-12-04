// The Setup Assistant (plan 11 §6, act 2): inside Care, after Hello signed the operator in.
// W1 what was set up, W2 the team, W3 their sign-in cards, W4 done.

import {
  ArrowLeft,
  ArrowRight,
  Building2,
  ChevronRight,
  CircleAlert,
  ClipboardList,
  DoorOpen,
  Package,
  Pill,
  Plus,
  Printer,
  Receipt,
  Trash2,
  TriangleAlert,
  UserPlus,
  Users,
} from "lucide-react";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";

import { QR } from "../shared/qr";
import { Button, CareIcon, Field, Head, Note, Progress } from "../shared/ui";
import { cx, digits, GENDERS, phoneLocal, reducedMotion } from "../shared/util";
import { seed, type Created, type Member, type Summary } from "./api";
import { Surface, useGo } from "./root";

type Screen = "w1" | "w2" | "w3" | "w4";

function Tile({ icon, num, label, items }: { icon: ReactNode; num: ReactNode; label: string; items: string[] }) {
  return (
    <details className="tile">
      <summary>
        <span className="tile-ico">{icon}</span>
        <span className="tile-num">{num}</span>
        <span className="tile-label">{label}</span>
        <span className="tile-chev">
          <ChevronRight className="ic chev" aria-hidden="true" />
        </span>
      </summary>
      <ul className="tile-list">
        {items.map((i) => (
          <li key={i}>{i}</li>
        ))}
      </ul>
    </details>
  );
}

const blank = (role: string): Member => ({ first_name: "", last_name: "", role, phone: "", gender: "" });

export default function Assistant() {
  const go = useGo();
  const [s, setS] = useState<Summary | null>(null);
  const [problem, setProblem] = useState("");
  const startAtTeam = new URLSearchParams(location.search).get("step") === "team";
  const [screen, setScreen] = useState<Screen>(startAtTeam ? "w2" : "w1");
  const [team, setTeam] = useState<Member[]>([]);
  const [created, setCreated] = useState<Created[]>([]);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [skipped, setSkipped] = useState(false);
  const stage = useRef<HTMLDivElement>(null);

  useEffect(() => {
    seed<Summary>("GET", "/_seed/setup/summary").then((r) => {
      if (!r.ok) return setProblem(r.message);
      const d = r.data;
      for (const k of ["departments", "rooms", "beds", "forms", "medicines", "roles"] as const) d[k] = (d[k] || []) as never;
      setS(d);
      setTeam([blank(r.data.roles[0]?.key || "")]);
    });
  }, []);

  useEffect(() => {
    const h = stage.current?.querySelector<HTMLElement>(".s-title");
    requestAnimationFrame(() => h?.focus({ preventScroll: true }));
    stage.current?.closest(".assist")?.scrollTo({ top: 0, behavior: reducedMotion() ? "auto" : "smooth" });
  }, [screen, s]);

  const finishLater = () => go("/admin/seed");
  const steps: Screen[] = skipped ? ["w1", "w2", "w4"] : ["w1", "w2", "w3", "w4"];
  const show = (next: Screen) => {
    setErrors({});
    setScreen(next);
  };

  async function submitTeam(e: FormEvent) {
    e.preventDefault();
    if (!s || busy) return;
    if (team.length === 0) {
      setSkipped(true);
      return show("w4");
    }
    const errs: Record<string, string> = {};
    const seen = new Map<string, string>();
    team.forEach((m, i) => {
      if (!m.first_name.trim()) errs[`members.${i}.first_name`] = "Enter at least a first name.";
      const d = phoneLocal(m.phone).replace(/\D/g, "");
      if (!/^[6-9]\d{9}$/.test(d)) errs[`members.${i}.phone`] = "Enter a 10-digit mobile number.";
      else if (seen.has(d)) errs[`members.${i}.phone`] = `Already used for ${seen.get(d)}. Each person needs their own number.`;
      else seen.set(d, m.first_name.trim() || `person ${i + 1}`);
    });
    if (Object.keys(errs).length) return setErrors(errs);
    setBusy(true);
    const r = await seed<{ members: Created[] }>("POST", "/_seed/setup/team", {
      members: team.map((m) => ({ ...m, phone: "+91" + phoneLocal(m.phone).replace(/\D/g, "") })),
    });
    setBusy(false);
    if (!r.ok) {
      setErrors(Object.keys(r.fields).length ? r.fields : { _: r.message });
      return;
    }
    setCreated(r.data.members);
    setSkipped(false);
    setTeam([]);
    show("w3");
  }

  let body: ReactNode = null;
  if (problem) {
    body = (
      <>
        <Head title="The Setup Assistant cannot start" desc={problem} icon={false} />
        <div className="s-actions">
          <span className="spacer" />
          <Button onClick={finishLater}>Go to This box</Button>
        </div>
      </>
    );
  } else if (!s) {
    body = (
      <div className="opening">
        <CareIcon className="opening-icon" />
        <p className="s-desc">Opening the Setup Assistant…</p>
      </div>
    );
  } else if (screen === "w1") {
    const pharmacy = s.template.prices;
    const meds = s.medicines.slice(0, 8).map((m) => (m.price ? `${m.name} · ₹${m.price}` : m.name));
    if (s.medicines.length > meds.length) meds.push(`and ${s.medicines.length - meds.length} more`);
    const rooms = s.beds.length ? `${s.rooms.length} + ${s.beds.length}` : String(s.rooms.length);
    body = (
      <form
        onSubmit={(e) => {
          e.preventDefault();
          show("w2");
        }}
      >
        <Head title={`Welcome to Care, ${s.first_name}.`} desc={`${s.facility.name} is set up. Here is what’s ready.`} icon={false} />
        <div className="s-body">
          <div className="tiles">
            <Tile icon={<Building2 className="ic" />} num={s.departments.length} label="Departments" items={s.departments} />
            <Tile icon={<DoorOpen className="ic" />} num={rooms} label={s.beds.length ? "Rooms and beds" : "Rooms"} items={[...s.rooms, ...s.beds]} />
            {s.forms.length > 0 ? (
              <Tile icon={<ClipboardList className="ic" />} num={s.forms.length} label="Forms" items={s.forms} />
            ) : (
              <Tile
                icon={<Receipt className="ic" />}
                num="On"
                label="Billing"
                items={["An invoice after each sale", "Prices include tax (MRP)", "Cash is the default payment", "Stock within 3 months of expiry is held back"]}
              />
            )}
            <Tile icon={<Pill className="ic" />} num={s.medicines.length} label={pharmacy ? "Medicines, with prices" : "Medicines (add prices later)"} items={meds} />
          </div>
          {pharmacy && (
            <Note icon={<TriangleAlert className="ic" aria-hidden="true" />} warn>
              The prices are rough starting points. Check them before you sell.
            </Note>
          )}
          <p className="hint">You can change all of this in Care, under the {s.template.noun}’s settings.</p>
        </div>
        <div className="s-actions">
          <span className="spacer" />
          <button type="submit" className="btn btn-primary">
            Continue
            <ArrowRight className="ic" aria-hidden="true" />
          </button>
        </div>
      </form>
    );
  } else if (screen === "w2") {
    const setRow = (i: number, patch: Partial<Member>) => setTeam((t) => t.map((m, k) => (k === i ? { ...m, ...patch } : m)));
    body = (
      <form onSubmit={submitTeam} noValidate>
        <Head title="Who works with you?" desc="Add the people who will use Care. Each gets their own sign-in. You can also do this later." icon={false} />
        <div className="s-body">
          <div>
            {team.length === 0 && (
              <Note icon={<Users className="ic" aria-hidden="true" />}>No one added yet. You can add your team now, or later from Admin → This box.</Note>
            )}
            {team.map((m, i) => {
              const role = s.roles.find((r) => r.key === m.role) || s.roles[0];
              const name = m.first_name || m.last_name ? `${m.first_name} ${m.last_name}`.trim() : `Person ${i + 1}`;
              const initials = ((m.first_name[0] || "") + (m.last_name[0] || "")).toUpperCase() || String(i + 1);
              return (
                <fieldset className="person" key={i}>
                  <legend className="person-legend">
                    <span className="avatar avatar-sm" aria-hidden="true">
                      {initials}
                    </span>
                    <span>{name}</span>
                  </legend>
                  <Button variant="ghost" className="btn-icon person-remove" aria-label={`Remove ${name}`} onClick={() => setTeam((t) => t.filter((_, k) => k !== i))}>
                    <Trash2 className="ic" aria-hidden="true" />
                  </Button>
                  <div className="grid2 keep">
                    <Field label="First name" error={errors[`members.${i}.first_name`]}>
                      {(p) => <input {...p} className="input" autoComplete="off" value={m.first_name} onChange={(e) => setRow(i, { first_name: e.target.value })} />}
                    </Field>
                    <Field label="Last name" optional>
                      {(p) => <input {...p} className="input" autoComplete="off" value={m.last_name} onChange={(e) => setRow(i, { last_name: e.target.value })} />}
                    </Field>
                  </div>
                  <div className="grid3">
                    <Field label="Role" hint={`Department: ${role?.department}`} error={errors[`members.${i}.role`]}>
                      {(p) => (
                        <select {...p} className="select" value={m.role} onChange={(e) => setRow(i, { role: e.target.value })}>
                          {s.roles.map((r) => (
                            <option key={r.key} value={r.key}>
                              {r.label}
                            </option>
                          ))}
                        </select>
                      )}
                    </Field>
                    <Field label="Phone" error={errors[`members.${i}.phone`]}>
                      {(p) => (
                        <div className="ig">
                          <span className="ig-addon" aria-hidden="true">
                            +91
                          </span>
                          <input
                            {...p}
                            className="input"
                            type="tel"
                            inputMode="tel"
                            autoComplete="off"
                            maxLength={11}
                            aria-label="Phone number, after +91"
                            value={phoneLocal(m.phone)}
                            onChange={(e) => setRow(i, { phone: digits(e.target.value) })}
                          />
                        </div>
                      )}
                    </Field>
                    <Field label="Gender" optional error={errors[`members.${i}.gender`]}>
                      {(p) => (
                        <select {...p} className="select" value={m.gender} onChange={(e) => setRow(i, { gender: e.target.value })}>
                          {GENDERS.map(([v, l]) => (
                            <option key={v || "none"} value={v}>
                              {v ? l : "Not given"}
                            </option>
                          ))}
                        </select>
                      )}
                    </Field>
                  </div>
                </fieldset>
              );
            })}
          </div>
          <div>
            <Button variant="outline" size="sm" onClick={() => setTeam((t) => [...t, blank(s.roles[0]?.key || "")])}>
              <Plus className="ic" aria-hidden="true" />
              Add person
            </Button>
          </div>
          {errors._ && (
            <p className="err" role="alert">
              <CircleAlert className="ic" aria-hidden="true" />
              <span>{errors._}</span>
            </p>
          )}
        </div>
        <div className="s-actions">
          {!startAtTeam && (
            <Button variant="tertiary" onClick={() => show("w1")}>
              <ArrowLeft className="ic" aria-hidden="true" />
              Back
            </Button>
          )}
          <span className="spacer" />
          <Button
            variant="ghost"
            onClick={() => {
              setSkipped(true);
              show("w4");
            }}
          >
            Skip for now
          </Button>
          <button type="submit" className="btn btn-primary" disabled={busy} aria-busy={busy || undefined}>
            {team.length ? "Create sign-ins" : "Continue"}
            <ArrowRight className="ic" aria-hidden="true" />
          </button>
        </div>
      </form>
    );
  } else if (screen === "w3") {
    body = <Cards s={s} created={created} onDone={() => show("w4")} />;
  } else {
    body = <Ready s={s} skipped={skipped} go={go} />;
  }

  return (
    <Surface>
      <div className="assist a-rise" role="dialog" aria-modal="true" aria-labelledby="assist-label">
        <div className="assist-col">
          <div className="assist-bar">
            <span className="assist-brand">
              <CareIcon className="assist-icon" />
              <span id="assist-label">Setup Assistant</span>
            </span>
            <span className="spacer" />
            <Button variant="ghost" size="sm" onClick={finishLater}>
              {screen === "w4" ? "Close" : "Finish later"}
            </Button>
          </div>
          <div className="card-shell">
            <div className="card">
              <div className="card-inner">
                {s && !problem ? <Progress steps={steps} current={screen} /> : <div className="progress" />}
                <div key={screen} ref={stage} className={cx("screen", "anim-in-fwd")}>
                  {body}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Surface>
  );
}

function Cards({ s, created, onDone }: { s: Summary; created: Created[]; onDone: () => void }) {
  const host = s.ip || s.name;
  const print = () => {
    const style = document.createElement("style");
    // Print the cards only: everything else on the page is hidden for the printout.
    style.textContent =
      "@media print{body *{visibility:hidden!important}.seed-print,.seed-print *{visibility:visible!important}" +
      ".seed-print{position:absolute;left:0;top:0;width:100%}.care-seed-surface .assist{position:static;overflow:visible;background:none;backdrop-filter:none}}";
    document.head.appendChild(style);
    window.print();
    setTimeout(() => style.remove(), 1000);
  };
  return (
    <>
      <Head title="Give these to your team" desc="Each person signs in with their own card. Ask them to change the password in their profile after signing in." icon={false} />
      <div className="s-body">
        <Note icon={<TriangleAlert className="ic" aria-hidden="true" />} warn>
          These passwords are shown only now. Print the cards or write them down before you continue.
        </Note>
        <div className="cards-grid seed-print">
          {created.map((p) => (
            <article className="staff-card" key={p.username} aria-label={`Sign-in card for ${p.name}`}>
              <header className="sc-head">
                <CareIcon className="sc-icon" />
                <span>{s.facility.name}</span>
              </header>
              <div className="sc-body">
                <div>
                  <h2 className="sc-name">{p.name}</h2>
                  <p className="sc-role">
                    {p.role} · {p.department}
                  </p>
                  <dl className="sc-dl">
                    <div>
                      <dt>Username</dt>
                      <dd>{p.username}</dd>
                    </div>
                    <div>
                      <dt>First password</dt>
                      <dd>{p.password}</dd>
                    </div>
                  </dl>
                </div>
                <figure className="sc-qr">
                  <QR text={`https://${host}/login`} label={`QR code that opens Care's sign-in page at ${host}`} />
                  <figcaption>Scan to sign in</figcaption>
                </figure>
              </div>
              <p className="sc-foot">
                Sign in at <b>{s.name}</b> or <b>{host}</b>. New phone? First open <b>http://{host}/_seed/trust</b>.
              </p>
            </article>
          ))}
        </div>
      </div>
      <div className="s-actions">
        <span className="spacer" />
        <Button variant="outline" onClick={print}>
          <Printer className="ic" aria-hidden="true" />
          Print cards
        </Button>
        <Button onClick={onDone}>
          Done
          <ArrowRight className="ic" aria-hidden="true" />
        </Button>
      </div>
    </>
  );
}

function Ready({ s, skipped, go }: { s: Summary; skipped: boolean; go: (to: string) => void }) {
  useEffect(() => {
    seed("POST", "/_seed/setup/finish", {});
  }, []);
  const PrimaryIcon = s.finish.primary.icon === "package" ? Package : UserPlus;
  return (
    <>
      <div className="finale" aria-hidden="true">
        <CareIcon className="finale-icon" />
      </div>
      <Head
        title={`${s.facility.name} is ready.`}
        desc={skipped ? "Add your team any time from Admin → This box." : `Your team can sign in at ${s.name} from any device that trusts this box.`}
        center
        icon={false}
      />
      <div className="s-body">
        <div className="finale-actions">
          <Button size="lg" onClick={() => go(s.finish.primary.path)}>
            <PrimaryIcon className="ic" aria-hidden="true" />
            {s.finish.primary.label}
          </Button>
          <Button size="lg" variant="outline-primary" onClick={() => go(s.finish.secondary.path)}>
            {s.finish.secondary.label}
          </Button>
        </div>
        <p className="hint center">Updates, backups and device trust live in Admin → This box.</p>
      </div>
    </>
  );
}
