import { Check, CircleAlert, CircleCheck, Circle, CircleX, LoaderCircle } from "lucide-react";
import { useId, type ReactNode, type ButtonHTMLAttributes } from "react";

import careIcon from "./assets/care-icon.svg";
import careLogo from "./assets/care-logo.svg";
import { cx } from "./util";

export const CareIcon = ({ className = "s-icon" }: { className?: string }) => (
  <img className={className} src={careIcon} alt="" aria-hidden="true" />
);
export const CareLogo = ({ className = "care-wordmark" }: { className?: string }) => (
  <img className={className} src={careLogo} alt="Care" />
);

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "outline" | "outline-primary" | "ghost" | "tertiary" | "destructive";
  size?: "sm" | "lg";
  busy?: boolean;
};

export function Button({ variant = "primary", size, busy, className, children, disabled, ...rest }: ButtonProps) {
  return (
    <button
      type="button"
      className={cx("btn", `btn-${variant}`, size && `btn-${size}`, className)}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
      {...rest}
    >
      {busy && <LoaderCircle className="ic spin" aria-hidden="true" />}
      {children}
    </button>
  );
}

/** A labelled field: label, control, hint and error. The control gets the id passed to children. */
export function Field({
  label,
  hint,
  error,
  optional,
  srLabel,
  children,
  className,
}: {
  label: ReactNode;
  hint?: ReactNode;
  error?: string;
  optional?: boolean;
  srLabel?: boolean;
  className?: string;
  children: (props: { id: string; "aria-describedby": string; "aria-invalid"?: true }) => ReactNode;
}) {
  const id = useId();
  return (
    <div className={cx("field", className)}>
      <label className={cx("label", srLabel && "sr-only")} htmlFor={id}>
        {label}
        {optional && <span className="opt"> (optional)</span>}
      </label>
      {children({ id, "aria-describedby": `${id}-hint ${id}-err`, "aria-invalid": error ? true : undefined })}
      {hint && (
        <p className="hint" id={`${id}-hint`}>
          {hint}
        </p>
      )}
      {error && (
        <p className="err" id={`${id}-err`}>
          <CircleAlert className="ic" aria-hidden="true" />
          <span>{error}</span>
        </p>
      )}
    </div>
  );
}

/** A radio choice drawn as a card. */
export function Choice({
  name,
  value,
  checked,
  onChange,
  icon,
  title,
  sub,
  chips,
  className,
  lang,
}: {
  name: string;
  value: string;
  checked: boolean;
  onChange: (v: string) => void;
  icon?: ReactNode;
  title: ReactNode;
  sub?: ReactNode;
  chips?: string[];
  className?: string;
  lang?: string;
}) {
  return (
    <label className={cx("choice", className)}>
      <input type="radio" name={name} value={value} checked={checked} onChange={() => onChange(value)} />
      {icon && <span className="choice-icon">{icon}</span>}
      <span className="choice-text">
        <span className="choice-title" lang={lang}>
          {title}
        </span>
        {sub && <span className="choice-sub">{sub}</span>}
        {chips && (
          <span className="chips">
            {chips.map((c) => (
              <span className="chip" key={c}>
                {c}
              </span>
            ))}
          </span>
        )}
      </span>
      <span className="tick">
        <Check className="ic" aria-hidden="true" />
      </span>
    </label>
  );
}

export function Note({ icon, children, warn }: { icon: ReactNode; children: ReactNode; warn?: boolean }) {
  return (
    <p className={cx("note", warn && "callout-warn")}>
      {icon}
      <span>{children}</span>
    </p>
  );
}

export type StepState = "pending" | "running" | "done" | "error";
const STATE_WORDS: Record<StepState, string> = { done: "done", running: "in progress", pending: "waiting", error: "failed" };

export function StepItem({ label, state, children }: { label: ReactNode; state: StepState; children?: ReactNode }) {
  const Icon = state === "done" ? CircleCheck : state === "running" ? LoaderCircle : state === "error" ? CircleX : Circle;
  return (
    <li className="pitem" data-state={state}>
      <Icon className="ic pi-ico" aria-hidden="true" />
      <span>
        <span className="pi-label">{label}</span>
        {children}
        <span className="sr-only"> ({STATE_WORDS[state]})</span>
      </span>
    </li>
  );
}

/** The heading of a screen. */
export function Head({ title, desc, center, icon = true }: { title: ReactNode; desc?: ReactNode; center?: boolean; icon?: boolean }) {
  return (
    <header className={cx("s-head", center && "s-head--center")}>
      <div className="s-titles">
        <h1 className="s-title" tabIndex={-1}>
          {title}
        </h1>
        {desc && <p className="s-desc">{desc}</p>}
      </div>
      {icon && <CareIcon />}
    </header>
  );
}

/** Segments for the steps of a flow. */
export function Progress({ steps, current }: { steps: string[]; current: string }) {
  const i = steps.indexOf(current);
  if (i < 0) return <div className="progress" />;
  return (
    <div className="progress">
      <ol className="progress-bar" aria-hidden="true">
        {steps.map((s, k) => (
          <li key={s} className={k < i ? "done" : k === i ? "current" : ""} />
        ))}
      </ol>
      <span className="progress-text">
        {i + 1} of {steps.length}
      </span>
    </div>
  );
}
