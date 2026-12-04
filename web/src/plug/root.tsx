import { useRouter } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";

/** Every element of the plug sits in .care-seed, where its scoped styles and tokens apply. */
export function Root({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <div className={`care-seed ${className}`}>{children}</div>;
}

/** A full-screen surface over Care's shell, in its own .care-seed root (plan 11 R1: plugs cannot
 * hide Care's sidebar, so the Setup Assistant draws over it). */
export function Surface({ children }: { children: ReactNode }) {
  return createPortal(<div className="care-seed care-seed-surface">{children}</div>, document.body);
}

/** Navigates with Care's router (shared with the host), or the browser when there is none. */
export function useGo() {
  let router: ReturnType<typeof useRouter> | undefined;
  try {
    router = useRouter();
  } catch {
    router = undefined;
  }
  return (to: string) => {
    if (!router) return location.assign(to);
    const [path, query = ""] = to.split("?");
    router.navigate({ to: path, search: Object.fromEntries(new URLSearchParams(query)) });
  };
}
