export const cx = (...c: (string | false | null | undefined)[]) => c.filter(Boolean).join(" ");

export const digits = (s: string) => String(s || "").replace(/\D/g, "");

/** "+919876543210" or "9876543210" as "98765 43210", for an input after a "+91" prefix. */
export function phoneLocal(s: string) {
  let d = digits(s);
  if (d.length === 12 && d.startsWith("91")) d = d.slice(2);
  return d.length === 10 ? d.slice(0, 5) + " " + d.slice(5) : d;
}

export type OS = "android" | "ios" | "windows" | "mac" | "linux";

export function detectOS(): OS {
  const ua = navigator.userAgent;
  if (/Android/i.test(ua)) return "android";
  if (/iPhone|iPad|iPod/i.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)) return "ios";
  if (/Windows/i.test(ua)) return "windows";
  if (/Macintosh|Mac OS X/i.test(ua)) return "mac";
  return "linux";
}

export const reducedMotion = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

/** Care's user genders; "" is "prefer not to say". */
export const GENDERS: [string, string][] = [
  ["female", "Female"],
  ["male", "Male"],
  ["non_binary", "Non-binary"],
  ["transgender", "Transgender"],
  ["", "Prefer not to say"],
];

/** A username suggestion from a name, as Hello's account screen shows it. */
export function suggestUsername(first: string, last: string) {
  const slug = (s: string) => String(s || "").normalize("NFKD").toLowerCase().replace(/[^a-z0-9_-]/g, "");
  let u = slug(first);
  if (u.length < 3) u = (u + slug(last)).slice(0, 16);
  return u;
}
