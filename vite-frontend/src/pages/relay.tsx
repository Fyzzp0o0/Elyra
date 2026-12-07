import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { AnimatedPage } from "@/components/animated-page";
import { TunnelMonitorView } from "@/components/lazy-charts";
import { PageHeader, PageTabs } from "@/components/page-kit";
import { getStoredValue, setStoredValue } from "@/utils/identity-storage";
import { useI18n } from "@/i18n";
import TunnelPage from "@/pages/tunnel";
import TopologyPage from "@/pages/topology";

export type RelayTab = "canvas" | "tunnels" | "quality";

/** Route state for deep-linking (e.g. clicking "3 隧道" on a server card). */
export interface RelayPageState {
  tab?: RelayTab;
  query?: string;
}

const TAB_KEY = "elyra_relay_tab";

function readTab(): RelayTab {
  try {
    const v = getStoredValue(localStorage, TAB_KEY);

    if (v === "canvas" || v === "tunnels" || v === "quality") return v;
  } catch {
    // Remembering the tab is only a convenience.
  }

  return "canvas";
}

const TABS: Array<{ key: RelayTab; label: string }> = [
  { key: "canvas", label: "画布" },
  { key: "tunnels", label: "列表" },
  { key: "quality", label: "质量" },
];

/** Tunnel latency, throughput and errors over time (was 监控 → 隧道). */
function QualityView() {
  return <TunnelMonitorView />;
}

/** 中转: relay lines per landing, plus the tunnel and rule pages. */
export default function RelayPage() {
  const { t } = useI18n();
  const location = useLocation();
  const navigate = useNavigate();
  const routeState = (location.state ?? {}) as RelayPageState;
  const [tab, setTabState] = useState<RelayTab>(routeState.tab ?? readTab());
  const [initialTunnelQuery, setInitialTunnelQuery] = useState(
    routeState.tab === "tunnels" ? (routeState.query ?? "") : "",
  );

  const setTab = (next: RelayTab) => {
    setTabState(next);
    try {
      setStoredValue(localStorage, TAB_KEY, next);
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    const s = location.state as RelayPageState | null;

    if (s?.tab) {
      setTab(s.tab);
      if (s.tab === "tunnels" && s.query !== undefined) {
        setInitialTunnelQuery(s.query);
      }
      navigate(location.pathname, { replace: true });
    }
  }, [location.pathname, location.state, navigate]);

  return (
    <AnimatedPage className="px-4 py-6 lg:px-10 lg:py-8">
      <PageHeader
        description={t(
          "画布建链与全局拓扑;列表做精确管理;线路视角在画布内切换;质量是隧道数据的监控视图",
        )}
        title={t("隧道管理")}
      />
      <PageTabs
        tabs={TABS.map((item) => ({ ...item, label: t(item.label) }))}
        value={tab}
        onChange={setTab}
      />
      {tab === "canvas" ? (
        <TopologyPage embedded />
      ) : tab === "quality" ? (
        <QualityView />
      ) : (
        <TunnelPage
          embedded
          initialQuery={initialTunnelQuery}
          onInitialQueryConsumed={() => setInitialTunnelQuery("")}
        />
      )}
    </AnimatedPage>
  );
}
