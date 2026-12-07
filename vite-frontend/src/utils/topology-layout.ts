import type { TopologyOverviewEdge, TopologyOverviewNode } from "@/api";

/**
 * Layered DAG layout for the topology canvas.
 *
 * The 用户 pseudo node (id 0) roots the graph; every real node's depth is its
 * hop distance from the root, so 入口 nodes share the first column, 中转 the
 * next, and 落地 the last. Nodes no tunnel references (isolated servers) sit
 * in column 0 under the root. Layout is deterministic: within a column nodes
 * are ordered by first-seen edge order.
 */

export interface LayoutNode extends TopologyOverviewNode {
  x: number;
  y: number;
  depth: number;
}

export interface LayoutEdge extends TopologyOverviewEdge {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  path: string;
}

export interface TopologyLayout {
  nodes: LayoutNode[];
  edges: LayoutEdge[];
  width: number;
  height: number;
  columns: number;
}

export const COLUMN_WIDTH = 260;
export const ROW_HEIGHT = 132;
export const NODE_WIDTH = 180;
export const NODE_HEIGHT = 72;
const PAD_X = 40;
const PAD_Y = 40;

export function layoutTopology(
  nodes: TopologyOverviewNode[],
  edges: TopologyOverviewEdge[],
): TopologyLayout {
  const byID = new Map<number, TopologyOverviewNode>();

  for (const n of nodes) {
    if (n.id > 0) byID.set(n.id, n);
  }

  // Depth = hop distance from the 用户 pseudo node.
  const depth = new Map<number, number>();

  depth.set(0, 0);
  const adjacency = new Map<number, number[]>();

  for (const e of edges) {
    const list = adjacency.get(e.source) ?? [];

    list.push(e.target);
    adjacency.set(e.source, list);
  }
  const queue: number[] = [0];

  while (queue.length > 0) {
    const cur = queue.shift()!;
    const next = (depth.get(cur) ?? 0) + 1;

    for (const to of adjacency.get(cur) ?? []) {
      if (to === 0) continue;
      if (!depth.has(to) || (depth.get(to) ?? 0) < next) {
        depth.set(to, next);
        queue.push(to);
      }
    }
  }
  for (const n of nodes) {
    if (!depth.has(n.id)) depth.set(n.id, 0);
  }

  // Group by column, keep edge order for a stable vertical arrangement.
  const columns = new Map<number, LayoutNode[]>();

  for (const n of nodes) {
    const d = depth.get(n.id) ?? 0;
    const col = columns.get(d) ?? [];

    col.push({ ...n, x: 0, y: 0, depth: d });
    columns.set(d, col);
  }
  const maxDepth = Math.max(0, ...[...columns.keys()]);
  const maxRows = Math.max(1, ...[...columns.values()].map((c) => c.length));

  const width = (maxDepth + 1) * COLUMN_WIDTH + PAD_X * 2;
  const height = maxRows * ROW_HEIGHT + PAD_Y * 2;
  const centerY = height / 2;

  const positions = new Map<number, { x: number; y: number }>();

  for (const [d, col] of columns) {
    const x = PAD_X + d * COLUMN_WIDTH + COLUMN_WIDTH / 2;
    const total = col.length * ROW_HEIGHT;

    col.forEach((node, i) => {
      const y = centerY - total / 2 + i * ROW_HEIGHT + ROW_HEIGHT / 2;

      node.x = x;
      node.y = y;
      positions.set(node.id, { x, y });
    });
  }

  const layoutEdges: LayoutEdge[] = [];

  for (const e of edges) {
    const from = positions.get(e.source);
    const to = positions.get(e.target);

    if (!from || !to) continue;
    const x1 = from.x + NODE_WIDTH / 2;
    const x2 = to.x - NODE_WIDTH / 2;
    const bend = Math.max(48, (x2 - x1) / 2);

    layoutEdges.push({
      ...e,
      x1,
      y1: from.y,
      x2,
      y2: to.y,
      path: `M ${x1} ${from.y} C ${x1 + bend} ${from.y}, ${x2 - bend} ${to.y}, ${x2} ${to.y}`,
    });
  }

  return {
    nodes: [...columns.values()].flat(),
    edges: layoutEdges,
    width,
    height,
    columns: maxDepth + 1,
  };
}
