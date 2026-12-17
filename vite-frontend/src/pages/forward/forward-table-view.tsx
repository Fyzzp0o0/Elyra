// ForwardTableView: 表格视图(ELYRA-024 步骤4,自 forward.tsx 抽取,纯搬移)。
import { useI18n } from "@/i18n";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { Switch } from "@/shadcn-bridge/heroui/switch";
import { formatTraffic } from "@/utils/traffic";
import {
  formatInAddress,
  formatRemoteAddress,
} from "@/pages/forward/address";
import { getStatusDisplay } from "@/pages/forward/forward-row-view";
import { UNCATEGORIZED_FORWARD_TUNNEL_NAME } from "@/pages/forward/grouping";
import {
  getForwardRowStatus,
  getForwardDisplayFlow,
} from "@/pages/forward/sortable";
import type { Forward } from "@/pages/forward/types";

export interface ForwardTableViewProps {
  sortedForwards: Forward[];
  selectMode: boolean;
  selectedIds: Set<number>;
  isAdmin: boolean;
  managedForwardIds: Set<number>;
  onToggleSelect: (id: number) => void;
  onOpenSheet: (id: number) => void;
  onServiceToggle: (forward: Forward) => void;
}

export function ForwardTableView({
  sortedForwards,
  selectMode,
  selectedIds,
  isAdmin,
  managedForwardIds,
  onToggleSelect,
  onOpenSheet,
  onServiceToggle,
}: ForwardTableViewProps) {
  const { t: tr } = useI18n();

  return (
    <div className="phone-card phone-card-fill overflow-x-auto rounded-xl border border-divider bg-content1">
      <table className="w-full min-w-[740px] text-left text-xs">
        <thead className="border-b border-divider bg-default-50/70 text-default-500">
          <tr>
            {selectMode && <th className="w-9 px-3 py-2.5" />}
            <th className="px-3 py-2.5 font-medium">{tr("规则名称")}</th>
            <th className="px-3 py-2.5 font-medium">{tr("所属隧道")}</th>
            <th className="px-3 py-2.5 font-medium">{tr("入口 → 目标")}</th>
            <th className="px-3 py-2.5 text-right font-medium">
              {tr("流量")}
            </th>
            {!selectMode && (
              <th className="px-3 py-2.5 text-right font-medium">
                {tr("状态")}
              </th>
            )}
          </tr>
        </thead>
        <tbody className="divide-y divide-divider">
          {sortedForwards.map((forward) => {
            const statusDisplay = getStatusDisplay(forward.status);
            const isManaged = isAdmin && managedForwardIds.has(forward.id);
            const canToggle = forward.status === 1 || forward.status === 0;
            const selected = selectMode && selectedIds.has(forward.id);
            const rowStatus = getForwardRowStatus(forward.status);

            return (
              <tr
                key={forward.id}
                className={`cursor-pointer transition-colors ${
                  selected ? "bg-default-100" : "hover:bg-default-50"
                }`}
                onClick={() =>
                  selectMode
                    ? onToggleSelect(forward.id)
                    : onOpenSheet(forward.id)
                }
              >
                {selectMode && (
                  <td
                    className="px-3 py-2.5"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <Checkbox
                      isSelected={selected}
                      onValueChange={() => onToggleSelect(forward.id)}
                    />
                  </td>
                )}
                <td className="max-w-[14rem] px-3 py-2.5">
                  <div className="flex items-center gap-2">
                    <span
                      className={`h-2 w-2 shrink-0 rounded-full ${
                        rowStatus === "ok"
                          ? "bg-success"
                          : rowStatus === "bad"
                            ? "bg-danger"
                            : rowStatus === "warn"
                              ? "bg-warning"
                              : "bg-default-300"
                      }`}
                      title={statusDisplay.text}
                    />
                    <span className="truncate font-medium text-foreground">
                      {forward.name}
                    </span>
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
                  </div>
                </td>
                <td className="max-w-[10rem] truncate px-3 py-2.5 text-default-500">
                  {forward.tunnelName || UNCATEGORIZED_FORWARD_TUNNEL_NAME}
                </td>
                <td className="max-w-[18rem] truncate px-3 py-2.5 font-mono text-default-500">
                  {formatInAddress(forward.inIp, forward.inPort) || "-"} →{" "}
                  {formatRemoteAddress(forward.remoteAddr) || "-"}
                </td>
                <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums text-foreground">
                  {formatTraffic(getForwardDisplayFlow(forward))}
                </td>
                {!selectMode && (
                  <td
                    className="whitespace-nowrap px-3 py-2.5 text-right"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {canToggle ? (
                      <Switch
                        isSelected={Boolean(forward.serviceRunning)}
                        size="sm"
                        onValueChange={() => void onServiceToggle(forward)}
                      />
                    ) : (
                      <span className="text-default-400">
                        {statusDisplay.text}
                      </span>
                    )}
                  </td>
                )}
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
