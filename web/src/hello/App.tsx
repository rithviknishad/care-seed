// Hello: the welcome before Care (plan 11 §6, act 1). One question per screen; the first person
// through creates the account that runs Care, and Hello signs them in to Care at the end.

import {
  ArrowLeft,
  ArrowRight,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  CircleX,
  Eye,
  EyeOff,
  Info,
  Pill,
  RefreshCw,
  ShieldCheck,
  Stethoscope,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from "react";

import careMono from "../shared/assets/care-mono.svg";
import { ipOf, TrustSteps } from "../shared/trust";
import { Button, CareIcon, CareLogo, Choice, Field, Head, Note, Progress, StepItem } from "../shared/ui";
import { cx, digits, GENDERS, phoneLocal, reducedMotion, suggestUsername } from "../shared/util";
import { call, emptyAnswers, type Answers, type Job, type Regions, type SetupState, type Template } from "./api";
import { ClockScreen, clockWrong, DiskScreen } from "./Board";

type Screen = "loading" | "claimed" | "closed" | "error" | "h0" | "h1" | "h2" | "h3" | "h4" | "h5" | "h6" | "h7" | "h8" | "h9" | "h10";
const STEPS: Screen[] = ["h1", "h3", "h4", "h5", "h6", "h7", "h8"];
// Boards whose boot disk stays read-only ask for Care's data disk after the language.
const DISK_STEPS: Screen[] = ["h1", "h2", "h3", "h4", "h5", "h6", "h7", "h8"];

/** Care's languages (care_fe src/i18n.ts), in their own script. */
const LANGS = [
  { code: "en", native: "English", en: "" },
  { code: "hi", native: "हिन्दी", en: "Hindi" },
  { code: "ta", native: "தமிழ்", en: "Tamil" },
  { code: "ml", native: "മലയാളം", en: "Malayalam" },
  { code: "mr", native: "मराठी", en: "Marathi" },
  { code: "kn", native: "ಕನ್ನಡ", en: "Kannada" },
];
const GREETINGS: [string, string][] = [
  ["Hello", "en"],
  ["नमस्ते", "hi"],
  ["வணக்கம்", "ta"],
  ["നമസ്കാരം", "ml"],
  ["नमस्कार", "mr"],
  ["ನಮಸ್ಕಾರ", "kn"],
];

const ICONS: Record<string, ReactNode> = {
  stethoscope: <Stethoscope className="ic" aria-hidden="true" />,
  pill: <Pill className="ic" aria-hidden="true" />,
};

/** The screen where an answer's field is asked. */
function screenOf(field: string): Screen {
  if (field === "language") return "h1";
  if (field === "template") return "h3";
  if (field === "facility.name") return "h4";
  if (field.startsWith("facility.")) return "h5";
  if (field.startsWith("account.")) return "h6";
  if (field === "error_reports") return "h7";
  return "h6";
}

function detectLang() {
  for (const l of navigator.languages || [navigator.language || "en"]) {
    const c = String(l).toLowerCase().split("-")[0];
    if (LANGS.some((x) => x.code === c)) return c;
  }
  return "en";
}

function announce(msg: string) {
  const el = document.getElementById("live");
  if (!el) return;
  el.textContent = "";
  setTimeout(() => (el.textContent = msg), 60);
}

export function App() {
  if (location.pathname.startsWith("/_seed/trust")) return <TrustPage />;
  return <Hello />;
}

function Frame({ children, below }: { children: ReactNode; below?: ReactNode }) {
  return (
    <div className="hello">
      <div className="hello-main">
        <div className="hello-dots" aria-hidden="true" />
        <div className="hello-col">
          <CareLogo />
          <div className="card-shell">
            <div className="card">
              <div className="card-inner">{children}</div>
            </div>
          </div>
          {below}
        </div>
      </div>
      <footer className="strip">
        <img className="care-mono" src={careMono} alt="Care" />
      </footer>
      <div id="live" className="sr-only" aria-live="polite" />
    </div>
  );
}

function Hello() {
  const [screen, setScreen] = useState<Screen>("loading");
  const [dir, setDir] = useState<"fwd" | "back">("fwd");
  const [answers, setAnswers] = useState<Answers>(emptyAnswers);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [state, setState] = useState<SetupState | null>(null);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [regions, setRegions] = useState<Regions | null>(null);
  const [password, setPassword] = useState("");
  const [message, setMessage] = useState("");
  // This box asked for its data disk in this visit (H2 stays in the steps after it is done).
  const [diskStep, setDiskStep] = useState(false);
  const steps = diskStep ? DISK_STEPS : STEPS;

  const go = useCallback((next: Screen, back = false) => {
    setDir(back ? "back" : "fwd");
    setErrors({});
    setScreen(next);
    window.scrollTo({ top: 0, behavior: reducedMotion() ? "auto" : "smooth" });
  }, []);

  // Start: who holds the box, what was answered already, and where to resume.
  useEffect(() => {
    (async () => {
      const st = await call<SetupState>("GET", "state");
      if (!st.ok) {
        setMessage(st.message);
        return setScreen("error");
      }
      setState(st.data);
      if (st.data.state === "done") return setScreen("closed");
      if (st.data.claimed && !st.data.you) return setScreen("claimed");
      const claim = await call("POST", "claim", {});
      if (!claim.ok) {
        if (claim.code === "claimed") return setScreen("claimed");
        if (claim.code === "closed") return setScreen("closed");
        setMessage(claim.message);
        return setScreen("error");
      }
      const [t, r, a] = await Promise.all([
        call<Template[]>("GET", "templates"),
        call<Regions>("GET", "regions"),
        call<{ answers: Answers }>("GET", "answers"),
      ]);
      if (t.ok) setTemplates(t.data);
      if (r.ok) setRegions(r.data);
      const saved = a.ok ? a.data.answers : emptyAnswers();
      if (!saved.language) saved.language = detectLang();
      if (!saved.template && t.ok && t.data[0]) saved.template = t.data[0].id;
      setAnswers(saved);
      if (st.data.board?.needs_disk || st.data.storage) setDiskStep(true);
      if (st.data.state === "applying" || st.data.state === "ready") return setScreen("h9");
      // A restart while the disk was set up: carry on where it was.
      if (st.data.storage && !st.data.storage.error) return setScreen("h2");
      setScreen(clockWrong(st.data) ? "h0" : "h1");
    })();
  }, []);

  // Keep an eye on Care while the questions are asked.
  useEffect(() => {
    if (!steps.includes(screen) || screen === "h2" || state?.care.ready) return;
    const t = setInterval(async () => {
      const st = await call<SetupState>("GET", "state");
      if (st.ok) setState(st.data);
    }, 5000);
    return () => clearInterval(t);
  }, [screen, state?.care.ready, steps]);

  const template = templates.find((t) => t.id === answers.template) || templates[0];
  const noun = template?.noun || "clinic";
  const facilityName = answers.facility.name.trim() || template?.placeholder || "your clinic";

  /** Saves the answers; on a problem shows it on the screen that asks for it. */
  async function save(next: Answers = answers): Promise<boolean> {
    setBusy(true);
    const r = await call<{ answers: Answers }>("PUT", "answers", next);
    setBusy(false);
    if (r.ok) return true;
    return showProblems(r);
  }

  function showProblems(r: { code: string; message: string; fields: Record<string, string>; status: number }) {
    if (r.code === "not_claimed") {
      // The box restarted or the claim lapsed: claim again and carry on.
      call("POST", "claim", {}).then((c) => !c.ok && c.code === "claimed" && setScreen("claimed"));
      setErrors({ _: "Please try again." });
      return false;
    }
    if (r.code === "closed") {
      setScreen("closed");
      return false;
    }
    const fields = r.fields || {};
    const keys = Object.keys(fields);
    if (keys.length === 0) {
      setErrors({ _: r.message });
      return false;
    }
    const where = screenOf(keys[0]);
    if (where !== screen) go(where, true);
    setTimeout(() => setErrors(fields), 0);
    announce(keys.length === 1 ? "One answer needs a fix." : `${keys.length} answers need a fix.`);
    return false;
  }

  const set = (patch: (a: Answers) => void) =>
    setAnswers((a) => {
      const copy: Answers = JSON.parse(JSON.stringify(a));
      patch(copy);
      return copy;
    });

  const next = async (e: FormEvent, to: Screen, check?: () => Record<string, string>) => {
    e.preventDefault();
    if (busy) return;
    const problems = check ? check() : {};
    if (Object.keys(problems).length) {
      setErrors(problems);
      announce("Please check your answers.");
      return;
    }
    if (await save()) go(to);
  };

  const step = steps.includes(screen) ? screen : "";
  const needsDisk = !!state?.board?.needs_disk;
  const background =
    state && !state.care.ready && !needsDisk && steps.includes(screen) ? (
      <p className="bg-status" role="status">
        <RefreshCw className="ic spin-slow" aria-hidden="true" />
        Care is getting ready in the background. It takes a few minutes the first time.
      </p>
    ) : null;

  let body: ReactNode;
  switch (screen) {
    case "loading":
      body = <Loading />;
      break;
    case "error":
      body = (
        <>
          <Head title="Hello can't reach the box" desc={message} />
          <Button onClick={() => location.reload()}>
            <RefreshCw className="ic" aria-hidden="true" />
            Try again
          </Button>
        </>
      );
      break;
    case "closed":
      body = (
        <>
          <Head title="Care is set up" desc="This box already has its administrator. Sign in to Care with your username and password." />
          <a className="btn btn-primary btn-lg" href="/login">
            Sign in to Care
            <ArrowRight className="ic" aria-hidden="true" />
          </a>
        </>
      );
      break;
    case "claimed":
      body = (
        <>
          <Head
            title="Someone is setting up this box"
            desc="Another phone or computer started setting up Care a moment ago. Finish there, or wait 15 minutes and try again here."
          />
          <Note icon={<Info className="ic" aria-hidden="true" />}>
            Is that you on another device? On the box, run <code className="mono">sudo care setup reset</code>, then reload this page.
          </Note>
          <div className="s-actions">
            <span className="spacer" />
            <Button onClick={() => location.reload()}>
              <RefreshCw className="ic" aria-hidden="true" />
              Try again
            </Button>
          </div>
        </>
      );
      break;
    case "h0":
      body = state && <ClockScreen state={state} onDone={() => go("h1")} />;
      break;
    case "h1":
      body = (
        <form onSubmit={(e) => next(e, needsDisk ? "h2" : "h3")} noValidate>
          <Greeting />
          <Head title="Choose your language" desc="Let's set up Care on this box. It takes about five minutes." center icon={false} />
          <div className="s-body">
            <fieldset className="fs">
              <legend className="sr-only">Language</legend>
              <div className="lang-grid">
                {LANGS.map((l) => (
                  <Choice
                    key={l.code}
                    className="choice--lang"
                    name="lang"
                    value={l.code}
                    lang={l.code}
                    checked={answers.language === l.code}
                    onChange={(v) => set((a) => (a.language = v))}
                    title={l.native}
                    sub={l.en || " "}
                  />
                ))}
              </div>
            </fieldset>
            <p className="hint center">Care will use this language. You can change it at any time in Care.</p>
          </div>
          <Actions busy={busy} error={errors._} />
        </form>
      );
      break;
    case "h2":
      body = state && (
        <DiskScreen
          state={state}
          onBack={() => go("h1", true)}
          onDone={() => {
            call<SetupState>("GET", "state").then((r) => r.ok && setState(r.data));
            go("h3");
          }}
          actions={(p) => <Actions {...p} />}
        />
      );
      break;
    case "h3":
      body = (
        <form onSubmit={(e) => next(e, "h4")} noValidate>
          <Head title="What is this box for?" desc="Care sets itself up to match. You can change any of it later." />
          <div className="s-body">
            <fieldset className="fs">
              <legend className="sr-only">Purpose of this box</legend>
              <div className="choices">
                {templates.map((t) => (
                  <Choice
                    key={t.id}
                    name="template"
                    value={t.id}
                    checked={answers.template === t.id}
                    onChange={(v) => set((a) => (a.template = v))}
                    icon={ICONS[t.icon] || <Stethoscope className="ic" aria-hidden="true" />}
                    title={t.label}
                    sub={t.summary}
                    chips={t.preview}
                  />
                ))}
              </div>
            </fieldset>
          </div>
          <Actions busy={busy} error={errors._} onBack={() => go("h1", true)} />
        </form>
      );
      break;
    case "h4":
      body = (
        <form
          onSubmit={(e) =>
            next(e, "h5", (): Record<string, string> => {
              const v = answers.facility.name.trim();
              if (!v) return { "facility.name": `Enter the name of your ${noun}.` };
              if (v.length < 2 || v.length > 100) return { "facility.name": "Use 2 to 100 characters." };
              return {};
            })
          }
          noValidate
        >
          <Head title={`What is your ${noun} called?`} />
          <div className="s-body">
            <Field label={`Name of your ${noun}`} srLabel hint="Your team will see this name in Care." error={errors["facility.name"]}>
              {(p) => (
                <input
                  {...p}
                  className="input input-lg"
                  value={answers.facility.name}
                  placeholder={template?.placeholder}
                  autoComplete="organization"
                  maxLength={100}
                  autoFocus
                  onChange={(e) => set((a) => (a.facility.name = e.target.value))}
                />
              )}
            </Field>
          </div>
          <Actions busy={busy} error={errors._} onBack={() => go("h3", true)} />
        </form>
      );
      break;
    case "h5":
      body = <PlaceScreen answers={answers} set={set} regions={regions} errors={errors} busy={busy} onBack={() => go("h4", true)} onSubmit={(e) => next(e, "h6", () => checkPlace(answers, regions))} />;
      break;
    case "h6":
      body = (
        <AccountScreen
          answers={answers}
          set={set}
          imageBox={!!state?.board?.profile}
          facilityName={facilityName}
          password={password}
          setPassword={setPassword}
          errors={errors}
          busy={busy}
          onBack={() => go("h5", true)}
          onSubmit={async (e) => {
            e.preventDefault();
            if (busy) return;
            const problems = checkAccount(answers, password);
            if (Object.keys(problems).length) {
              setErrors(problems);
              announce("Please check your answers.");
              return;
            }
            if (!(await save())) return;
            setBusy(true);
            const r = await call("POST", "apply", { password });
            setBusy(false);
            if (!r.ok) return showProblems(r);
            go("h7");
          }}
        />
      );
      break;
    case "h7":
      body = (
        <form
          onSubmit={(e) => {
            const v = answers.error_reports ?? true;
            set((a) => (a.error_reports = v));
            next(e, "h8");
          }}
          noValidate
        >
          <Head
            title="Send error reports?"
            desc="If something goes wrong, Care can send a report to the Care team at Open Healthcare Network so they can fix it."
          />
          <div className="s-body">
            <fieldset className="fs">
              <legend className="sr-only">Error reports</legend>
              <div className="choices">
                <Choice
                  name="reports"
                  value="send"
                  checked={answers.error_reports !== false}
                  onChange={() => set((a) => (a.error_reports = true))}
                  icon={<CircleAlert className="ic" aria-hidden="true" />}
                  title="Send error reports"
                  sub="Reports go only while this box is online. They say what went wrong and on which page."
                />
                <Choice
                  name="reports"
                  value="off"
                  checked={answers.error_reports === false}
                  onChange={() => set((a) => (a.error_reports = false))}
                  icon={<ShieldCheck className="ic" aria-hidden="true" />}
                  title="Don’t send"
                  sub="No reports are sent."
                />
              </div>
            </fieldset>
            <Note icon={<Info className="ic" aria-hidden="true" />}>
              You can change this later in Care, under <strong>Admin → This box</strong>.
            </Note>
          </div>
          <Actions busy={busy} error={errors._} />
        </form>
      );
      break;
    case "h8": {
      const addrs = state?.addresses || [];
      body = (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            go("h9");
          }}
        >
          <Head
            title="Make your devices trust this box"
            desc="Do this once on each phone and computer, so Care opens without a warning. Care keeps getting ready meanwhile."
          />
          <TrustSteps ip={ipOf(addrs)} addresses={addrs} />
          <div className="s-actions">
            <span className="spacer" />
            <Button variant="ghost" onClick={() => go("h9")}>
              Skip for now
            </Button>
            <button type="submit" className="btn btn-primary">
              Continue
              <ArrowRight className="ic" aria-hidden="true" />
            </button>
          </div>
        </form>
      );
      break;
    }
    case "h9":
      body = <Preparing facilityName={facilityName} onOpen={() => go("h10")} onFix={(field, msg) => {
        go(screenOf(field), true);
        setTimeout(() => setErrors({ [field]: msg }), 0);
      }} />;
      break;
    case "h10":
      body = <Opening username={answers.account.username} onFail={(m) => { setMessage(m); setScreen("closed"); }} />;
      break;
  }

  return (
    <Frame below={background}>
      {step ? <Progress steps={steps} current={step} /> : <div className="progress" />}
      <div key={screen} className={cx("screen", screen !== "loading" && (dir === "fwd" ? "anim-in-fwd" : "anim-in-back"))} ref={focusHeading}>
        {body}
      </div>
    </Frame>
  );
}

/** Moves focus to a new screen's heading, for screen readers and keyboards. */
function focusHeading(el: HTMLDivElement | null) {
  if (!el) return;
  requestAnimationFrame(() => {
    if (el.contains(document.activeElement) && document.activeElement !== document.body) return;
    const auto = el.querySelector<HTMLElement>("[autofocus]");
    (auto || el.querySelector<HTMLElement>(".s-title"))?.focus({ preventScroll: true });
  });
}

function Loading() {
  return (
    <div className="opening">
      <CareIcon className="opening-icon" />
      <p className="s-desc">Connecting to the box…</p>
    </div>
  );
}

function Greeting() {
  const [i, setI] = useState(0);
  const [out, setOut] = useState(false);
  useEffect(() => {
    if (reducedMotion()) return;
    const t = setInterval(() => {
      setOut(true);
      setTimeout(() => {
        setI((n) => (n + 1) % GREETINGS.length);
        setOut(false);
      }, 360);
    }, 2000);
    return () => clearInterval(t);
  }, []);
  const [word, lang] = GREETINGS[i];
  return (
    <div className="hero" aria-hidden="true">
      <CareIcon className="hero-icon" />
      <p className="greet">
        {reducedMotion() ? (
          <span className="greet-word" style={{ fontSize: 24 }}>
            Hello · नमस्ते · வணக்கம்
          </span>
        ) : (
          <span className={cx("greet-word", out && "out")} lang={lang}>
            {word}
          </span>
        )}
      </p>
    </div>
  );
}

function Actions({ busy, error, onBack, next = "Continue", destructive }: { busy: boolean; error?: string; onBack?: () => void; next?: string; destructive?: boolean }) {
  return (
    <>
      {error && (
        <p className="err" role="alert" style={{ marginTop: 16 }}>
          <CircleAlert className="ic" aria-hidden="true" />
          <span>{error}</span>
        </p>
      )}
      <div className="s-actions">
        {onBack && (
          <Button variant="tertiary" onClick={onBack}>
            <ArrowLeft className="ic" aria-hidden="true" />
            Back
          </Button>
        )}
        <span className="spacer" />
        <button type="submit" className={cx("btn", destructive ? "btn-destructive" : "btn-primary")} disabled={busy} aria-busy={busy || undefined}>
          {next}
          {!destructive && <ArrowRight className="ic" aria-hidden="true" />}
        </button>
      </div>
    </>
  );
}

function PhoneInput({ value, onChange, p, mobileOnly }: { value: string; onChange: (v: string) => void; p: object; mobileOnly?: boolean }) {
  return (
    <div className="ig">
      <span className="ig-addon" aria-hidden="true">
        +91
      </span>
      <input
        {...p}
        className="input"
        type="tel"
        inputMode="tel"
        autoComplete={mobileOnly ? "tel-national" : "off"}
        maxLength={13}
        value={phoneLocal(value)}
        aria-label="Phone number, after +91"
        onChange={(e) => onChange(e.target.value)}
      />
    </div>
  );
}

const isMobile = (s: string) => /^[6-9]\d{9}$/.test(phoneLocal(s).replace(/\D/g, ""));
const isLandline = (s: string) => /^0?[2-9]\d{7,9}$/.test(digits(s).replace(/^91(?=\d{10}$)/, ""));

function checkPlace(a: Answers, regions: Regions | null) {
  const f = a.facility;
  const e: Record<string, string> = {};
  if (!f.state) e["facility.state"] = "Choose a state.";
  const list = regions?.states.find((s) => s.name === f.state)?.districts || [];
  if (!list.some((d) => d.toLowerCase() === f.district.trim().toLowerCase()))
    e["facility.district"] = f.district.trim() ? `Choose a district in ${f.state} from the list.` : "Choose a district.";
  if (!/^[1-9][0-9]{5}$/.test(f.pincode.trim())) e["facility.pincode"] = "Enter the 6-digit pincode, like 682001.";
  if (!isMobile(f.phone) && !isLandline(f.phone)) e["facility.phone"] = "Enter a 10-digit mobile number, or a landline with its STD code.";
  return e;
}

function PlaceScreen({
  answers,
  set,
  regions,
  errors,
  busy,
  onBack,
  onSubmit,
}: {
  answers: Answers;
  set: (p: (a: Answers) => void) => void;
  regions: Regions | null;
  errors: Record<string, string>;
  busy: boolean;
  onBack: () => void;
  onSubmit: (e: FormEvent) => void;
}) {
  const f = answers.facility;
  const districts = regions?.states.find((s) => s.name === f.state)?.districts || [];
  return (
    <form onSubmit={onSubmit} noValidate>
      <Head title="Where is it, and how do patients call you?" desc="Care uses this to fill in addresses for your patients." />
      <div className="s-body">
        <div className="grid2">
          <Field label="State" error={errors["facility.state"]}>
            {(p) => (
              <select
                {...p}
                className="select"
                value={f.state}
                autoComplete="address-level1"
                onChange={(e) =>
                  set((a) => {
                    a.facility.state = e.target.value;
                    const list = regions?.states.find((s) => s.name === e.target.value)?.districts || [];
                    if (!list.includes(a.facility.district)) a.facility.district = "";
                  })
                }
              >
                <option value="">Choose a state</option>
                {regions?.states.map((s) => (
                  <option key={s.name} value={s.name}>
                    {s.name}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <Field label="District" error={errors["facility.district"]}>
            {(p) => (
              <>
                <input
                  {...p}
                  className="input"
                  list="district-list"
                  autoComplete="off"
                  placeholder={f.state ? "Type to search" : "Choose a state first"}
                  value={f.district}
                  onChange={(e) => set((a) => (a.facility.district = e.target.value))}
                />
                <datalist id="district-list">
                  {districts.map((d) => (
                    <option key={d} value={d} />
                  ))}
                </datalist>
              </>
            )}
          </Field>
        </div>
        <div className="grid2">
          <Field label="Pincode" error={errors["facility.pincode"]}>
            {(p) => (
              <input
                {...p}
                className="input"
                inputMode="numeric"
                autoComplete="postal-code"
                maxLength={6}
                placeholder="682001"
                value={f.pincode}
                onChange={(e) => set((a) => (a.facility.pincode = e.target.value.replace(/\D/g, "")))}
              />
            )}
          </Field>
          <Field label="Phone" hint="A mobile, or a landline with its STD code." error={errors["facility.phone"]}>
            {(p) => <PhoneInput p={p} value={f.phone} onChange={(v) => set((a) => (a.facility.phone = v))} />}
          </Field>
        </div>
        <Field label="Address" optional error={errors["facility.address"]}>
          {(p) => (
            <textarea
              {...p}
              className="input"
              rows={2}
              autoComplete="street-address"
              value={f.address}
              onChange={(e) => set((a) => (a.facility.address = e.target.value))}
            />
          )}
        </Field>
      </div>
      <Actions busy={busy} error={errors._} onBack={onBack} />
    </form>
  );
}

// Django's rules, as far as a browser can check them (the box checks all four).
function pwRules(pw: string, a: Answers) {
  const lp = pw.toLowerCase();
  const parts = [a.account.first_name, a.account.last_name, a.account.username].map((s) => (s || "").toLowerCase()).filter((s) => s.length >= 3);
  return {
    len: pw.length >= 8,
    digits: pw.length > 0 && !/^\d+$/.test(pw),
    similar: pw.length > 0 && !parts.some((s) => lp.includes(s) && s.length * 2 >= lp.length),
  };
}
const PW_TEXT = { len: "At least 8 characters", digits: "Not only numbers", similar: "Not like your name or username" };

function checkAccount(a: Answers, pw: string) {
  const ac = a.account;
  const e: Record<string, string> = {};
  if (!ac.first_name.trim()) e["account.first_name"] = "Enter your first name.";
  if (!ac.last_name.trim()) e["account.last_name"] = "Enter your last name.";
  if (!isMobile(ac.phone)) e["account.phone"] = "Enter a 10-digit mobile number.";
  if (!/^[a-z0-9_-]{3,}$/.test(ac.username)) e["account.username"] = "Use 3 or more letters, numbers, - or _.";
  const r = pwRules(pw, a);
  if (!pw) e["account.password"] = "Choose a password.";
  else if (!r.len) e["account.password"] = "Use at least 8 characters.";
  else if (!r.digits) e["account.password"] = "Add a letter or a symbol, not only numbers.";
  else if (!r.similar) e["account.password"] = "This is too close to your name or username.";
  if (ac.email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(ac.email)) e["account.email"] = "Enter a valid email, or leave it empty.";
  return e;
}

function AccountScreen({
  answers,
  set,
  imageBox,
  facilityName,
  password,
  setPassword,
  errors,
  busy,
  onBack,
  onSubmit,
}: {
  answers: Answers;
  set: (p: (a: Answers) => void) => void;
  /** A box made from an image: the account can also sign in to the box itself over SSH. */
  imageBox: boolean;
  facilityName: string;
  password: string;
  setPassword: (s: string) => void;
  errors: Record<string, string>;
  busy: boolean;
  onBack: () => void;
  onSubmit: (e: FormEvent) => void;
}) {
  const ac = answers.account;
  const [show, setShow] = useState(false);
  const touched = useRef(!!ac.username);
  const rules = pwRules(password, answers);
  const autoUser = (first: string, last: string) => !touched.current && suggestUsername(first, last);
  return (
    <form onSubmit={onSubmit} noValidate>
      <Head title="Create your account" desc={`You will run Care at ${facilityName}. You can add your team next.`} />
      <div className="s-body">
        <div className="grid2 keep">
          <Field label="First name" error={errors["account.first_name"]}>
            {(p) => (
              <input
                {...p}
                className="input"
                autoComplete="given-name"
                autoFocus
                value={ac.first_name}
                onChange={(e) =>
                  set((a) => {
                    a.account.first_name = e.target.value;
                    const u = autoUser(e.target.value, a.account.last_name);
                    if (u !== false) a.account.username = u;
                  })
                }
              />
            )}
          </Field>
          <Field label="Last name" error={errors["account.last_name"]}>
            {(p) => (
              <input
                {...p}
                className="input"
                autoComplete="family-name"
                value={ac.last_name}
                onChange={(e) =>
                  set((a) => {
                    a.account.last_name = e.target.value;
                    const u = autoUser(a.account.first_name, e.target.value);
                    if (u !== false) a.account.username = u;
                  })
                }
              />
            )}
          </Field>
        </div>
        <Field label="Your phone" hint="Care needs a phone number for every account." error={errors["account.phone"]}>
          {(p) => <PhoneInput p={p} mobileOnly value={ac.phone} onChange={(v) => set((a) => (a.account.phone = v))} />}
        </Field>
        <fieldset className="fs field">
          <legend className="label">
            Gender <span className="opt">(optional)</span>
          </legend>
          <div className="radios">
            {GENDERS.map(([v, l]) => (
              <label className="rchip" key={v || "none"}>
                <input type="radio" name="gender" value={v} checked={ac.gender === v} onChange={() => set((a) => (a.account.gender = v))} />
                <span>{l}</span>
              </label>
            ))}
          </div>
        </fieldset>
        <Field label="Username" hint="You will sign in with this." error={errors["account.username"]}>
          {(p) => (
            <input
              {...p}
              className="input"
              autoComplete="username"
              autoCapitalize="none"
              spellCheck={false}
              value={ac.username}
              onChange={(e) => {
                touched.current = true;
                set((a) => (a.account.username = e.target.value.toLowerCase().trim()));
              }}
            />
          )}
        </Field>
        <Field label="Password" error={errors["account.password"]}>
          {(p) => (
            <>
              <div className="pw">
                <input
                  {...p}
                  aria-describedby={`pw-checks ${p["aria-describedby"]}`}
                  className="input"
                  type={show ? "text" : "password"}
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
                <button type="button" className="pw-toggle" aria-label={show ? "Hide password" : "Show password"} aria-pressed={show} onClick={() => setShow(!show)}>
                  {show ? <EyeOff className="ic" aria-hidden="true" /> : <Eye className="ic" aria-hidden="true" />}
                </button>
              </div>
              <ul className="checks" id="pw-checks">
                {(Object.keys(PW_TEXT) as (keyof typeof PW_TEXT)[]).map((k) => (
                  <li key={k} className={rules[k] ? "ok" : ""}>
                    {rules[k] ? <CircleCheck className="ic" aria-hidden="true" /> : <CircleX className="ic" aria-hidden="true" style={{ opacity: 0.4 }} />}
                    <span>
                      <span className="sr-only">{rules[k] ? "Met: " : "Not yet: "}</span>
                      {PW_TEXT[k]}
                    </span>
                  </li>
                ))}
                <li>
                  <Info className="ic" aria-hidden="true" />
                  <span>Not a common password</span>
                </li>
              </ul>
            </>
          )}
        </Field>
        <details className="disclose" open={!!errors["account.email"] || !!ac.email || !!errors["box.ssh_key"] || !!answers.box?.ssh_key}>
          <summary>
            <ChevronRight className="ic chev" aria-hidden="true" />
            More options
          </summary>
          <div className="disclose-body">
            <Field label="Email" optional hint="Leave it empty if the box will stay offline." error={errors["account.email"]}>
              {(p) => (
                <input
                  {...p}
                  className="input"
                  type="email"
                  autoComplete="email"
                  placeholder="asha@example.com"
                  value={ac.email}
                  onChange={(e) => set((a) => (a.account.email = e.target.value.trim()))}
                />
              )}
            </Field>
            {imageBox && (
              <div style={{ display: "grid", gap: 16, marginTop: 16 }}>
                <div className="field">
                  <label className="check check--plain">
                    <input
                      type="checkbox"
                      checked={answers.box?.password !== false}
                      onChange={(e) => set((a) => (a.box = { ...a.box, password: e.target.checked }))}
                    />
                    <span>
                      Also sign in to this box over SSH as <code className="mono">care</code> with this password
                    </span>
                  </label>
                  <p className="hint">For maintenance: the account can use sudo. Changing your password in Care later does not change it here.</p>
                </div>
                <Field
                  label="SSH public key"
                  optional
                  hint={
                    <>
                      One line from a <code className="mono">.pub</code> file, like <code className="mono">ssh-ed25519 AAAA… you@laptop</code>. It signs in as{" "}
                      <code className="mono">care</code> too.
                    </>
                  }
                  error={errors["box.ssh_key"]}
                >
                  {(p) => (
                    <textarea
                      {...p}
                      className="input mono"
                      rows={3}
                      spellCheck={false}
                      autoCapitalize="off"
                      placeholder="ssh-ed25519 AAAA…"
                      value={answers.box?.ssh_key || ""}
                      onChange={(e) => set((a) => (a.box = { ...a.box, ssh_key: e.target.value }))}
                    />
                  )}
                </Field>
              </div>
            )}
          </div>
        </details>
      </div>
      <Actions busy={busy} error={errors._} onBack={onBack} next="Create account" />
    </form>
  );
}

const STEP_LABEL = (id: string, name: string) =>
  ({ database: "Database", migrate: "Preparing Care", clinic: `Setting up ${name}`, signin: "Signing you in" })[id] || id;

function Preparing({ facilityName, onOpen, onFix }: { facilityName: string; onOpen: () => void; onFix: (field: string, msg: string) => void }) {
  const [job, setJob] = useState<Job | null>(null);
  const [lost, setLost] = useState(false);
  const [retrying, setRetrying] = useState(false);
  const opened = useRef(false);

  useEffect(() => {
    let stop = false;
    const poll = async () => {
      const r = await call<Job>("GET", "progress");
      if (stop) return;
      if (r.ok) {
        setJob(r.data);
        if (r.data.ready && !opened.current) {
          opened.current = true;
          announce("Care is ready.");
          setTimeout(onOpen, 700);
          return;
        }
      } else if (r.code === "no_job") {
        setLost(true);
      }
      setTimeout(poll, 2000);
    };
    poll();
    return () => {
      stop = true;
    };
  }, [onOpen]);

  const retry = async () => {
    setRetrying(true);
    const r = await call("POST", "apply", { password: "" });
    setRetrying(false);
    if (!r.ok && r.fields["account.password"]) {
      onFix("account.password", "Enter your password again.");
      return;
    }
    if (!r.ok) {
      const [field, msg] = Object.entries(r.fields)[0] || [];
      if (field) onFix(field, msg);
      return;
    }
    setJob(null);
    setLost(false);
  };

  const err = job?.error;
  return (
    <>
      <Head title="Getting Care ready…" desc="This happens once. After today, Care starts in seconds." center icon={false} />
      <div className="s-body">
        <ol className="plist" aria-live="polite">
          {(job?.steps || []).map((s) => (
            <StepItem key={s.id} label={STEP_LABEL(s.id, facilityName)} state={s.state}>
              {s.id === "migrate" && s.state === "running" && !!s.done && (
                <>
                  <span className="pmeta">{s.total ? `${s.done} of ${s.total}` : `${s.done} done`}</span>
                  {!!s.total && (
                    <span className="pbar" aria-hidden="true">
                      <span style={{ width: `${Math.min(100, (s.done / s.total) * 100)}%` }} />
                    </span>
                  )}
                </>
              )}
            </StepItem>
          ))}
        </ol>
        {lost && !err && (
          <div className="alert" role="alert">
            <CircleX className="ic" aria-hidden="true" />
            <div>
              <p className="alert-t">The box restarted while Care was being set up.</p>
              <p className="alert-d">Nothing is lost. Enter your password again to carry on.</p>
              <Button size="sm" onClick={() => onFix("account.password", "Enter your password again.")}>
                Enter it again
              </Button>
            </div>
          </div>
        )}
        {err && (
          <div className="alert" role="alert">
            <CircleX className="ic" aria-hidden="true" />
            <div>
              <p className="alert-t">Couldn’t finish setting up {facilityName}.</p>
              <p className="alert-d">{err.message}</p>
              {err.field ? (
                <Button size="sm" onClick={() => onFix(err.field, err.message)}>
                  Fix it
                </Button>
              ) : (
                <Button size="sm" busy={retrying} onClick={retry}>
                  <RefreshCw className="ic" aria-hidden="true" />
                  Try again
                </Button>
              )}
              {err.details && (
                <details className="disclose" style={{ marginTop: 8 }}>
                  <summary>
                    <ChevronRight className="ic chev" aria-hidden="true" />
                    Details
                  </summary>
                  <pre className="pre">{err.details}</pre>
                </details>
              )}
            </div>
          </div>
        )}
      </div>
    </>
  );
}

function Opening({ username, onFail }: { username: string; onFail: (m: string) => void }) {
  const done = useRef(false);
  useEffect(() => {
    if (done.current) return;
    done.current = true;
    (async () => {
      const r = await call<{ access: string; refresh: string; language: string; next: string }>("POST", "handoff", {});
      if (!r.ok) return onFail(r.message);
      // Care reads these when it starts (care_fe src/common/constants.tsx, AuthLayout.tsx).
      localStorage.setItem("care_access_token", r.data.access);
      localStorage.setItem("care_refresh_token", r.data.refresh);
      if (r.data.language) localStorage.setItem("i18nextLng", r.data.language);
      setTimeout(() => location.replace(r.data.next), 900);
    })();
  }, [onFail]);
  return (
    <div className="opening">
      <CareIcon className="opening-icon" />
      <h1 className="s-title" tabIndex={-1}>
        Opening Care…
      </h1>
      <p className="s-desc">
        Signing you in as <strong>{username}</strong>.
      </p>
      <div className="indet" aria-hidden="true">
        <span />
      </div>
    </div>
  );
}

/** /_seed/trust: the trust steps on their own, for phones that scan the QR code (plain HTTP). */
function TrustPage() {
  const [addrs, setAddrs] = useState<string[]>([]);
  useEffect(() => {
    fetch("/_seed/setup/state")
      .then((r) => r.json())
      .then((s: SetupState) => setAddrs(s.addresses || []))
      .catch(() => {});
  }, []);
  const care = useMemo(() => addrs[0] || `https://${location.hostname}`, [addrs]);
  return (
    <Frame>
      <div className="screen">
        <Head title="Make this device trust Care" desc="Do this once, so Care opens without a warning." />
        <TrustSteps addresses={addrs} qr={false} />
        <div className="s-actions">
          <span className="spacer" />
          <a className="btn btn-primary" href={`${care}/login`}>
            Open Care
            <ArrowRight className="ic" aria-hidden="true" />
          </a>
        </div>
      </div>
    </Frame>
  );
}
