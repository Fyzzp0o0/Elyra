// ForwardDetailSheet: 规则详情 ActionSheet(ELYRA-024 自 forward.tsx 抽取,纯搬移)。
import type { ReactNode } from "react";
import { useI18n } from "@/i18n";
import { copyWithToast } from "@/utils/clipboard";
import { ActionSheet } from "@/components/action-sheet";
import { formatDate } from "@/components/page-kit";
import { formatTraffic } from "@/utils/traffic";
import {
  formatInAddress,
  hasMultipleAddresses,
} from "@/pages/forward/address";
import { getStatusDisplay, getStrategyDisplay } from "@/pages/forward/forward-row-view";
import { UNCATEGORIZED_FORWARD_TUNNEL_NAME } from "@/pages/forward/grouping";
import type { Forward } from "@/pages/forward/types";

export interface ForwardDetailSheetProps {
  forward: Forward | null;
  onClose: () => void;
  onEdit: (forward: Forward) => void;
  onServiceToggle: (forward: Forward) => void;
  onDiagnose: (forward: Forward) => void;
  onShowAddressModal: (addressString: string, port: number | null, title: string) => void;
  onResetFlow: (forward: Forward) => void;
  onDelete: (forward: Forward) => void;
}

export function ForwardDetailSheet({
  forward,
  onClose,
  onEdit,
  onServiceToggle,
  onDiagnose,
  onShowAddressModal,
  onResetFlow,
  onDelete,
}: ForwardDetailSheetProps) {
  const { t: tr } = useI18n();

  const getForwardFlowText = (f: Forward): string => {
    if ((f.inFlow || 0) + (f.outFlow || 0) > 0) {
      return `↑${formatTraffic(f.outFlow || 0)} ↓${formatTraffic(f.inFlow || 0)}`;
    }

    if ((f.federationShareFlow || 0) > 0) {
      return `${tr("共享")} ${formatTraffic(f.federationShareFlow || 0)}`;
    }

    return formatTraffic(0);
  };

  const directFlow = forward
    ? (forward.inFlow || 0) + (forward.outFlow || 0)
    : 0;
  const rows: Array<[string, ReactNode]> = forward
    ? ([
        [
          "入口",
          forward.inIp
            .split(",")
            .map((ip) => ip.trim())
            .filter(Boolean)
            .map((ip) => formatInAddress(ip, forward.inPort))
            .join("\n") || "-",
        ],
        [
          "目标",
          forward.remoteAddr
            .split(",")
            .map((addr) => addr.trim())
            .filter(Boolean)
            .join("\n") || "-",
        ],
        ["隧道", forward.tunnelName || UNCATEGORIZED_FORWARD_TUNNEL_NAME],
        hasMultipleAddresses(forward.remoteAddr)
          ? ["策略", getStrategyDisplay(forward.strategy).text]
          : null,
        ["流量", getForwardFlowText(forward)],
        formatDate(forward.createdTime, true)
          ? ["创建时间", formatDate(forward.createdTime, true)]
          : null,
      ].filter(Boolean) as Array<[string, ReactNode]>)
    : [];

  return (
    <ActionSheet
      actions={
        !forward
          ? []
          : [
              {
                key: "edit",
                label: "编辑",
                color: "primary" as const,
                onPress: () => onEdit(forward),
              },
              {
                key: "toggle",
                label: forward.serviceRunning ? "暂停" : "启用",
                disabled: forward.status !== 1 && forward.status !== 0,
                onPress: () => onServiceToggle(forward),
              },
              {
                key: "diagnose",
                label: "诊断",
                onPress: () => onDiagnose(forward),
              },
              {
                key: "copy-in",
                label: "复制入口",
                disabled: !formatInAddress(forward.inIp, forward.inPort),
                onPress: () =>
                  onShowAddressModal(forward.inIp, forward.inPort, "入口端口"),
              },
              {
                key: "copy-target",
                label: "复制目标",
                disabled: !forward.remoteAddr,
                onPress: () =>
                  onShowAddressModal(forward.remoteAddr, null, "目标地址"),
              },
              {
                key: "copy-name",
                label: "复制名称",
                onPress: () => void copyWithToast(forward.name, "已复制规则名"),
              },
              {
                key: "reset-flow",
                label: "流量清零",
                disabled: directFlow <= 0,
                onPress: () => onResetFlow(forward),
              },
              {
                key: "delete",
                label: "删除",
                color: "danger" as const,
                onPress: () => onDelete(forward),
              },
            ]
      }
      isOpen={Boolean(forward)}
      subtitle={forward && getStatusDisplay(forward.status).text}
      title={forward?.name ?? ""}
      onClose={onClose}
    >
      {forward && (
        <div className="space-y-2 text-sm">
          {rows.map(([k, v]) => (
            <div key={k} className="flex justify-between gap-3">
              <span className="shrink-0 text-default-500">{k}</span>
              <span className="min-w-0 whitespace-pre-line break-all text-right tabular-nums text-xs leading-5">
                {v}
              </span>
            </div>
          ))}
        </div>
      )}
    </ActionSheet>
  );
}
