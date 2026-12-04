// care_seed_fe: CARE Seed's plug in Care (plan 11 §3). Care loads it from the box itself:
// REACT_ENABLED_APPS=seed/care_seed_fe@/_seed/plug/assets/remoteEntry.js
import "../styles/care.css";
import "../styles/plug.css";

import { Server } from "lucide-react";
import { lazy, Suspense } from "react";

import { Root } from "./root";

const Assistant = lazy(() => import("./Assistant"));
const BoxPage = lazy(() => import("./BoxPage"));
const ResumeItem = lazy(() => import("./ResumeItem"));

// The solution of this box hides Care links it does not use (a pharmacy has no appointments).
const solution: { hidden_nav_items?: string[] } = await fetch("/_seed/plug/solution.json", { cache: "no-store" })
  .then((r) => (r.ok ? r.json() : {}))
  .catch(() => ({}));

const page = (el: React.ReactNode) => () => (
  <Root>
    <Suspense fallback={null}>{el}</Suspense>
  </Root>
);

const manifest = {
  plugin: "care_seed_fe",
  routes: {
    // Under /admin: Care's admin layout and its superuser guard apply.
    "/admin/seed": page(<BoxPage />),
    "/admin/seed/welcome": page(<Assistant />),
  },
  adminNavItems: [{ id: "seed.box", name: "This box", url: "/admin/seed", icon: <Server className="size-4" /> }],
  components: { FacilityHomeActions: ResumeItem },
  hiddenNavItems: solution.hidden_nav_items || [],
};

export default manifest;
