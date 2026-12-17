// ForwardRowView: 规则行渲染(ELYRA-024 自 forward.tsx 抽取,纯搬移)。
import { useI18n } from "@/i18n";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { Switch } from "@/shadcn-bridge/heroui/switch";
import { ListRow } from "@/components/page-kit";
import { formatTraffic } from "@/utils/traffic";
import {
  formatInAddress,
  formatRemoteAddress,
  hasMultipleAddresses,
} from "@/pages/forward/address";
import {
  SortableForwardRow,
  getForwardRowStatus,
  getForwardDisplayFlow,
} from "@/pages/forward/sortable";
import type { Forward } from "@/pages/forward/types";

// 获取状态显示
export function getStatusDisplay(status: number) {
  switch (status) {
    case 1:
      return { color: "success", text: "正常" };
    case 0:
      return { color: "warning", text: "暂停" };
    case -1:
      return { color: "danger", text: "异常" };
    default:
      return { color: "default", text: "未知" };
  }
}

// 获取策略显示
export function getStrategyDisplay(strategy: string) {
  switch (strategy) {
    case "fifo":
      return { color: "primary", text: "主备" };
    case "round":
      return { color: "success", text: "轮询" };
    case "rand":
      return { color: "warning", text: "随机" };
    default:
      return { color: "default", text: "未知" };
  }
}

export interface ForwardRowViewProps {
  forward: Forward;
  showTunnel: boolean;
  isAdmin: boolean;
  managedForwardIds: Set<number>;
  selectMode: boolean;
  selected: boolean;
  onServiceToggle: (forward: Forward) => void;
  onOpenSheet: (id: number) => void;
  onSelect: (id: number) => void;
}

// 渲染规则行
export function ForwardRowView({
  forward,
  showTunnel,
  isAdmin,
  managedForwardIds,
  selectMode,
  selected,
  onServiceToggle,
  onOpenSheet,
  onSelect,
}: ForwardRowViewProps) {
  const { t: tr } = useI18n();
  const statusDisplay = getStatusDisplay(forward.status);
  const isManaged = isAdmin && managedForwardIds.has(forward.id);
  const canToggle = forward.status === 1 || forward.status === 0;
  const meta = [
    `${formatInAddress(forward.inIp, forward.inPort) || "-"} → ${
      formatRemoteAddress(forward.remoteAddr) || "-"
    }`,
    showTunnel ? forward.tunnelName : "",
    formatTraffic(getForwardDisplayFlow(forward)),
  ];

  return (
    <SortableForwardRow key={forward.id} id={forward.id}>
      {(handle) => (
        <ListRow
          badges={
            <>
              {isManaged && (
                <Chip
                  className="shrink-0"
                  color="secondary"
                  size="sm"
                  variant="flat"
                >
                  {tr("节点托管")}
                </Chip>
              )}
              {forward.status !== 1 && (
                <Chip
                  className="shrink-0"
                  color={forward.status === -1 ? "danger" : "default"}
                  size="sm"
                  variant="flat"
                >
                  {statusDisplay.text}
                </Chip>
              )}
              {hasMultipleAddresses(forward.remoteAddr) && (
                <Chip className="shrink-0" size="sm" variant="flat">
                  {getStrategyDisplay(forward.strategy).text}
                </Chip>
              )}
            </>
          }
          meta={meta.filter(Boolean).join(" · ")}
          right={
            <>
              {canToggle && (
                <Switch
                  isSelected={Boolean(forward.serviceRunning)}
                  size="sm"
                  onValueChange={() => void onServiceToggle(forward)}
                />
              )}
              {handle}
            </>
          }
          selectMode={selectMode}
          selected={selected}
          status={getForwardRowStatus(forward.status)}
          statusTitle={statusDisplay.text}
          title={forward.name}
          onPress={() => onOpenSheet(forward.id)}
          onSelect={() => onSelect(forward.id)}
        />
      )}
    </SortableForwardRow>
  );
}
