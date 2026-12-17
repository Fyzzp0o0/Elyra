// ForwardGroupedView: 分组渲染区块(ELYRA-024 步骤5,自 forward.tsx 抽取,纯搬移)。
import type { ReactNode } from "react";
import {
  DndContext,
  DragEndEvent,
  pointerWithin,
  useSensors,
} from "@dnd-kit/core";
import {
  SortableContext,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { useI18n } from "@/i18n";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { SortableTunnelGroup } from "@/pages/forward/sortable";
import {
  buildTunnelGroupSortableId,
  buildTunnelGroupCollapseKey,
} from "@/pages/forward/grouping";
import type {
  Forward,
  ForwardUserGroup,
  ForwardGroupCollapsedMap,
} from "@/pages/forward/types";

export interface ForwardGroupedViewProps {
  groupedForwards: ForwardUserGroup[];
  isAdmin: boolean;
  tokenUserId: number | null;
  sensors: ReturnType<typeof useSensors>;
  sanitizedCollapsedTunnelGroups: ForwardGroupCollapsedMap;
  onDragEnd: (event: DragEndEvent) => void;
  onToggleCollapsed: (userId: number, tunnelKey: string) => void;
  renderRow: (forward: Forward, showTunnel: boolean) => ReactNode;
}

export function ForwardGroupedView({
  groupedForwards,
  isAdmin,
  tokenUserId,
  sensors,
  sanitizedCollapsedTunnelGroups,
  onDragEnd,
  onToggleCollapsed,
  renderRow,
}: ForwardGroupedViewProps) {
  const { t: tr } = useI18n();

  return (
    <div className="space-y-6">
      {groupedForwards.map((group) => {
        const isSelfGroup =
          isAdmin && tokenUserId !== null && group.userId === tokenUserId;
        const groupForwardCount = group.tunnels.reduce(
          (total, tunnel) => total + tunnel.items.length,
          0,
        );

        return (
          <section
            key={`group-${group.userId}-${group.userName}`}
            className="space-y-4"
          >
            {groupedForwards.length > 1 && (
              <div className="flex items-center gap-2 px-1">
                <span className="text-sm font-semibold">
                  {group.userName}
                </span>
                {isSelfGroup && (
                  <Chip size="sm" variant="flat">
                    {tr("我的")}
                  </Chip>
                )}
                <span className="text-xs text-default-400">
                  {tr("{count} 条规则", { count: groupForwardCount })}
                </span>
              </div>
            )}
            <DndContext
              collisionDetection={pointerWithin}
              sensors={sensors}
              onDragEnd={onDragEnd}
            >
              <SortableContext
                items={group.tunnels.map((tunnel) =>
                  buildTunnelGroupSortableId(group.userId, tunnel.tunnelKey),
                )}
                strategy={verticalListSortingStrategy}
              >
                <div className="space-y-4">
                  {group.tunnels.map((tunnel) => (
                    <SortableTunnelGroup
                      key={`group-${group.userId}-${tunnel.tunnelKey}`}
                      collapsed={
                        sanitizedCollapsedTunnelGroups[
                          buildTunnelGroupCollapseKey(
                            group.userId,
                            tunnel.tunnelKey,
                          )
                        ] === true
                      }
                      groupUserId={group.userId}
                      sensors={sensors}
                      tunnel={tunnel}
                      onDragEnd={onDragEnd}
                      onToggleCollapsed={() =>
                        onToggleCollapsed(group.userId, tunnel.tunnelKey)
                      }
                    >
                      {tunnel.items.map((forward) =>
                        renderRow(forward, false),
                      )}
                    </SortableTunnelGroup>
                  ))}
                </div>
              </SortableContext>
            </DndContext>
          </section>
        );
      })}
    </div>
  );
}
