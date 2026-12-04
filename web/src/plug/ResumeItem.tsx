// In the facility's "Configurations" menu (care_fe's FacilityHomeActions slot): a way back into
// the Setup Assistant for administrators who left it early.

import { Sparkles } from "lucide-react";
import { useEffect, useState } from "react";

import { seed, type Summary } from "./api";
import { useGo } from "./root";

export default function ResumeItem({ facility, className }: { facility: { id: string }; className?: string }) {
  const go = useGo();
  const [show, setShow] = useState(false);
  useEffect(() => {
    seed<Summary>("GET", "/_seed/setup/summary").then((r) => setShow(r.ok && r.data.assistant === "pending" && r.data.facility.id === facility.id));
  }, [facility.id]);
  if (!show) return null;
  return (
    <button type="button" className={className} style={{ gap: 8, cursor: "pointer", background: "transparent", width: "100%" }} onClick={() => go("/admin/seed/welcome")}>
      <Sparkles className="size-4" aria-hidden="true" />
      Finish setting up
    </button>
  );
}
