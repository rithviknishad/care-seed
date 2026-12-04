// "This box" (/admin/seed): the box's own page inside Care, for its administrators.

import { ArrowRight, Server, ShieldCheck, UserPlus } from "lucide-react";
import { useEffect, useState } from "react";

import { TrustSteps } from "../shared/trust";
import { Button, CareIcon } from "../shared/ui";
import { seed, type Summary } from "./api";
import { Root, useGo } from "./root";

type Status = {
  version: string;
  name: string;
  addresses: string[];
  ready: boolean;
  current: { images: Record<string, string>; fe: string };
  update_available: boolean;
  backup_at?: string;
  ca_fingerprint?: string;
};

const short = (ref = "") => {
  const i = ref.indexOf("sha256:");
  return i >= 0 ? ref.slice(i + 7, i + 19) : ref;
};

export default function BoxPage() {
  const go = useGo();
  const [status, setStatus] = useState<Status | null>(null);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [reports, setReports] = useState<boolean | null>(null);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");

  useEffect(() => {
    fetch("/_seed/api/status")
      .then((r) => r.json())
      .then(setStatus)
      .catch(() => setProblem("The box does not answer."));
    seed<Summary>("GET", "/_seed/setup/summary").then((r) => r.ok && setSummary(r.data));
    seed<{ error_reports: boolean }>("GET", "/_seed/box/settings").then((r) =>
      r.ok ? setReports(r.data.error_reports) : setProblem(r.message),
    );
  }, []);

  const toggleReports = async (on: boolean) => {
    setSaving(true);
    const r = await seed<{ error_reports: boolean }>("PUT", "/_seed/box/settings", { error_reports: on });
    setSaving(false);
    if (r.ok) setReports(r.data.error_reports);
    else setProblem(r.message);
  };

  const pending = summary?.assistant === "pending";
  const addrs = (status?.addresses || []).filter((a) => a !== "localhost").map((a) => `https://${a}`);
  const ip = (status?.addresses || []).find((a) => /^\d+\.\d+\.\d+\.\d+$/.test(a)) || "";
  return (
    <Root className="box-page">
      <div className="page-head">
        <h1 className="page-title">This box</h1>
        <p className="page-sub">Care runs on this box. Its addresses, its team, device trust, and versions.</p>
      </div>
      {problem && <p className="err">{problem}</p>}
      {pending && summary && (
        <section className="resume" aria-labelledby="resume-h">
          <CareIcon className="resume-icon" />
          <div className="resume-text">
            <h2 id="resume-h">Finish setting up {summary.facility.name}</h2>
            <p>Add your team and print their sign-in cards. It takes a few minutes.</p>
          </div>
          <Button onClick={() => go("/admin/seed/welcome")}>
            Continue
            <ArrowRight className="ic" aria-hidden="true" />
          </Button>
        </section>
      )}
      <div className="box-grid">
        <section className="ccard">
          <h2>
            <Server className="ic" aria-hidden="true" /> Care on {status?.name || "this box"}
          </h2>
          {status && <p className={`pill ${status.ready ? "pill-ok" : "pill-warn"}`}>{status.ready ? "Running" : "Getting ready"}</p>}
          <dl className="kv">
            <div>
              <dt>Addresses</dt>
              <dd>{addrs.join(", ") || "—"}</dd>
            </div>
            <div>
              <dt>Last backup</dt>
              <dd>{status?.backup_at ? new Date(status.backup_at).toLocaleString() : "None yet"}</dd>
            </div>
            <div>
              <dt>Versions</dt>
              <dd className="mono small">
                care {short(status?.current.images.care)} · web app {short(status?.current.fe)} · seed {status?.version}
              </dd>
            </div>
          </dl>
          <p className="hint">
            {status?.update_available ? "An update is available. " : ""}Updates and backups run on the box: <code className="mono">sudo care update</code>,{" "}
            <code className="mono">sudo care backup</code>.
          </p>
        </section>
        <section className="ccard">
          <h2>
            <UserPlus className="ic" aria-hidden="true" /> Your team
          </h2>
          <p className="muted">Add people with a role each, and print their sign-in cards.</p>
          <p>
            <Button variant="outline" onClick={() => go("/admin/seed/welcome?step=team")} disabled={!summary}>
              Add people
            </Button>
          </p>
        </section>
        <section className="ccard">
          <h2>
            <ShieldCheck className="ic" aria-hidden="true" /> Error reports
          </h2>
          <label className="check">
            <input type="checkbox" checked={!!reports} disabled={reports === null || saving} onChange={(e) => toggleReports(e.target.checked)} />
            <span>
              Send error reports to the Care team at Open Healthcare Network
              <span className="hint" style={{ display: "block" }}>
                Reports go only while this box is online. They say what went wrong and on which page. Reload Care after a change.
              </span>
            </span>
          </label>
        </section>
      </div>
      <section className="ccard trust-card">
        <h2>Make a device trust this box</h2>
        <TrustSteps ip={ip} addresses={addrs} />
        {status?.ca_fingerprint && (
          <p className="hint mono small" style={{ wordBreak: "break-all" }}>
            SHA-256 {status.ca_fingerprint}
          </p>
        )}
      </section>
    </Root>
  );
}
