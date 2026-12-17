// computeOrderedForwards: 规则列表过滤+排序纯函数
// (ELYRA-024 步骤3,自 forward.tsx 抽取,零行为变更)。
import type { Forward } from "@/pages/forward/types";

export interface ForwardFilterState {
  userId: string;
  tunnelId: string;
  name: string;
  inPort: string;
  remoteAddr: string;
}

// 根据筛选条件与排序顺序得到规则列表。
export function computeOrderedForwards(
  forwards: Forward[],
  forwardOrder: number[],
  searchParams: ForwardFilterState,
  isAdmin: boolean,
  sourceFilter: string,
  managedForwardIds: Set<number>,
): Forward[] {
  // 确保 forwards 数组存在且有效
  if (!forwards || forwards.length === 0) {
    return [];
  }

  let filteredForwards = forwards;

  if (isAdmin && sourceFilter !== "all") {
    filteredForwards = filteredForwards.filter((f) =>
      sourceFilter === "managed"
        ? managedForwardIds.has(f.id)
        : !managedForwardIds.has(f.id),
    );
  }

  if (searchParams.userId !== "all") {
    const targetUserId = parseInt(searchParams.userId);

    filteredForwards = filteredForwards.filter(
      (f) => f.userId === targetUserId || (targetUserId === 0 && !f.userId),
    );
  }
  if (searchParams.tunnelId !== "all") {
    const targetTunnelId = parseInt(searchParams.tunnelId);

    filteredForwards = filteredForwards.filter(
      (f) => f.tunnelId === targetTunnelId,
    );
  }
  if (searchParams.name.trim()) {
    const lowerName = searchParams.name.toLowerCase();

    filteredForwards = filteredForwards.filter(
      (f) => f.name && f.name.toLowerCase().includes(lowerName),
    );
  }
  if (searchParams.inPort.trim()) {
    const targetPort = parseInt(searchParams.inPort.trim());

    if (!isNaN(targetPort)) {
      filteredForwards = filteredForwards.filter(
        (f) => f.inPort === targetPort,
      );
    }
  }
  if (searchParams.remoteAddr.trim()) {
    const lowerAddr = searchParams.remoteAddr.toLowerCase();

    filteredForwards = filteredForwards.filter(
      (f) => f.remoteAddr && f.remoteAddr.toLowerCase().includes(lowerAddr),
    );
  }

  // 确保过滤后的规则列表有效
  if (!filteredForwards || filteredForwards.length === 0) {
    return [];
  }

  // 优先使用数据库中的 inx 字段进行排序
  const sortedByDb = [...filteredForwards].sort((a, b) => {
    const aInx = a.inx ?? 0;
    const bInx = b.inx ?? 0;

    if (aInx !== bInx) {
      return aInx - bInx;
    }

    return (a.id ?? 0) - (b.id ?? 0);
  });

  // 如果数据库中没有排序信息，则使用本地存储的顺序
  if (
    forwardOrder &&
    forwardOrder.length > 0 &&
    sortedByDb.every((f) => f.inx === undefined || f.inx === 0)
  ) {
    const forwardMap = new Map(filteredForwards.map((f) => [f.id, f]));
    const localSortedForwards: Forward[] = [];

    forwardOrder.forEach((id) => {
      const forward = forwardMap.get(id);

      if (forward) {
        localSortedForwards.push(forward);
      }
    });

    // 添加不在排序列表中的规则（新添加的）
    filteredForwards.forEach((forward) => {
      if (!forwardOrder.includes(forward.id)) {
        localSortedForwards.push(forward);
      }
    });

    return localSortedForwards;
  }

  return sortedByDb;
}
