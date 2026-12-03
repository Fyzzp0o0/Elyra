// The built-in status page theme: a standalone app served by the panel at
// /status/ (see go-backend/internal/statustheme). It shares the panel's
// styles and components but not its router, API client or service worker.
import { lazy, Suspense } from "react";
import ReactDOM from "react-dom/client";

import StatusPage from "./status-page";

import "@/themes/loader";
import { initThemeSystem } from "@/themes/registry";
import { ErrorBoundary } from "@/components/error-boundary";
import "@/styles/globals.css";
import { loadFlagFont } from "@/utils/flags";

// The panel's look (colour tokens, light/dark) as this browser last chose it.
initThemeSystem();
loadFlagFont();

// 池塘背景:与面板同款 ascii-pond 引擎,探针页全站游鱼。
const pondHost = document.createElement("div");
Object.assign(pondHost.style, {
  position: "fixed",
  inset: "0",
  zIndex: "0",
  pointerEvents: "none",
} as Partial<CSSStyleDeclaration>);
document.body.prepend(pondHost);
import("@/pond/pond.js").then(({ mount }) => {
  const isLight = !document.documentElement.classList.contains("dark");
  const inst = mount(pondHost, {
    theme: isLight ? "light" : "dark",
    palette: {
      dark: { page: [36, 35, 32] },
      light: { page: [245, 243, 237] },
    },
  });
  // 主题切换(状态页内切换深浅)时同步鱼塘配色。
  const observer = new MutationObserver(() => {
    inst.setTheme(!document.documentElement.classList.contains("dark"));
  });
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
});

// The charts (recharts) load only on a node's page.
const NodeDetail = lazy(() => import("./node-detail"));

// Two pages, so no router: /status/ and /status/node/<id on the page>.
// The backend answers every route with index.html.
const nodeMatch = window.location.pathname
  .slice(import.meta.env.BASE_URL.length)
  .match(/^node\/(\d+)\/?$/);

ReactDOM.createRoot(document.getElementById("root")!).render(
  <ErrorBoundary fullScreen>
    {nodeMatch ? (
      <Suspense fallback={null}>
        <NodeDetail id={Number(nodeMatch[1])} />
      </Suspense>
    ) : (
      <StatusPage />
    )}
  </ErrorBoundary>,
);
