// The agent's setup API (plan 11 §4). The claim is an HttpOnly cookie; X-Seed proves the call
// comes from this page.

export type Answers = {
  language: string;
  template: string;
  facility: { name: string; phone: string; state: string; district: string; pincode: string; address: string };
  account: { first_name: string; last_name: string; username: string; phone: string; email: string; gender: string };
  /** Signing in to the box itself over SSH as "care" (boxes made from an image). */
  box?: { password?: boolean; ssh_key?: string };
  error_reports?: boolean;
};

export const emptyAnswers = (): Answers => ({
  language: "",
  template: "",
  facility: { name: "", phone: "", state: "", district: "", pincode: "", address: "" },
  account: { first_name: "", last_name: "", username: "", phone: "", email: "", gender: "" },
});

export type SetupState = {
  state: "open" | "applying" | "ready" | "done";
  claimed: boolean;
  you: boolean;
  care: { ready: boolean };
  addresses: string[];
  assistant: string;
  /** The board: on one whose boot disk stays read-only, Care's data disk ("needed" until H2 sets it up). */
  board?: { profile: string; name: string; storage: string; disk: "" | "needed" | "ok" | "missing"; needs_disk: boolean };
  /** The box's clock: synced to network time, and what it says now. */
  clock?: { synced: boolean; unix_ms: number; restarting?: boolean };
  /** H2's work, once started. */
  storage?: StorageJob | null;
};

export type Disk = { id: string; size_bytes: number; model: string; transport: string; has_partitions: boolean; small: boolean };
export type StorageJob = { disk: string; steps: Step[]; error?: string };

export type Template = {
  id: string;
  label: string;
  noun: string;
  summary: string;
  icon: string;
  placeholder: string;
  preview: string[];
};

export type Regions = { country: string; country_name: string; phone_prefix: string; states: { name: string; districts: string[] }[] };

export type Step = { id: string; state: "pending" | "running" | "done" | "error"; done?: number; total?: number };
export type Job = { steps: Step[]; error: { field: string; message: string; details: string } | null; ready: boolean };

export type Result<T> =
  | { ok: true; status: number; data: T }
  | { ok: false; status: number; code: string; message: string; fields: Record<string, string> };

export async function call<T>(method: string, path: string, body?: unknown): Promise<Result<T>> {
  let res: Response;
  try {
    res = await fetch("/_seed/setup/" + path, {
      method,
      credentials: "same-origin",
      headers: { "X-Seed": "1", ...(body !== undefined ? { "Content-Type": "application/json" } : {}) },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch {
    return { ok: false, status: 0, code: "network", message: "The box does not answer. Check that this device is on the same network.", fields: {} };
  }
  const data = await res.json().catch(() => ({}));
  if (res.ok) return { ok: true, status: res.status, data: data as T };
  const e = (data && data.error) || {};
  return { ok: false, status: res.status, code: e.code || "error", message: e.message || `The box answered ${res.status}.`, fields: e.fields || {} };
}
