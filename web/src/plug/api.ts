// The agent's API for Care's superusers: the browser's Care access token is the credential
// (plan 11 §4.1). Care refreshes it in localStorage while a tab is open, so read it per call.

export type Summary = {
  first_name: string;
  facility: { id: string; name: string };
  assistant: string;
  template: { id: string; label: string; noun: string; prices: boolean };
  departments: string[];
  rooms: string[];
  beds: string[];
  forms: string[];
  medicines: { name: string; price?: string }[];
  settings: Record<string, string>;
  roles: { key: string; label: string; department: string }[];
  finish: Record<"primary" | "secondary", { label: string; icon: string; path: string }>;
  name: string;
  ip: string;
  addresses: string[];
};

export type Member = { first_name: string; last_name: string; role: string; phone: string; gender: string };
export type Created = { name: string; username: string; password: string; role: string; department: string };

export type Result<T> =
  | { ok: true; data: T }
  | { ok: false; status: number; message: string; details?: string; fields: Record<string, string> };

export async function seed<T>(method: string, path: string, body?: unknown): Promise<Result<T>> {
  const token = localStorage.getItem("care_access_token") || "";
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: { Authorization: `Bearer ${token}`, ...(body !== undefined ? { "Content-Type": "application/json" } : {}) },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    return { ok: false, status: 0, message: "The box does not answer.", fields: {} };
  }
  const data = await res.json().catch(() => ({}));
  if (res.ok) return { ok: true, data: data as T };
  const e = data?.error || {};
  return { ok: false, status: res.status, message: e.message || `The box answered ${res.status}.`, details: e.details, fields: e.fields || {} };
}
