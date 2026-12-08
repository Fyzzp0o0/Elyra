import type {
  NodeApiItem,
  TunnelApiItem,
  TunnelChainNodePayload,
} from "@/api/types";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";

import { Alert } from "@/shadcn-bridge/heroui/alert";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Modal } from "@/shadcn-bridge/heroui/modal";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { createTunnel, getNodeList, getTunnelList, updateTunnel } from "@/api";
import { TunnelMonitorView } from "@/components/lazy-charts";
import { LinesView } from "@/pages/relay-lines";

/** 画布上的机器卡片。 */
interface CanvasNode {
  id: number;
  name: string;
  region: string;
  x: number;
  y: number;
}

interface CanvasEdge {
  from: number;
  to: number;
}

const NODE_W = 172;
const NODE_H = 66;
const COL_W = 250;
const ROW_H = 120;

function payloadNode(nodeId: number): TunnelChainNodePayload {
  return { nodeId, protocol: "elyrax", strategy: "round" };
}

/**
 * TunnelCanvas — 画布建链编辑器(交互范式对齐 mmwx 画布编排,自研实现):
 * 左侧拖入机器,第一台即入口;从机器右缘圆点拉线连下一台,同级多台
 * 拉多条线 = 并行负载;最后无出线的唯一一台是落地。
 * 保存映射到现有 inNodeId/outNodeId/chainNodes,走 tunnel create/update。
 */
export function TunnelCanvas({
  initial,
  onSaved,
  name,
  transport,
  shape,
  onReady,
}: {
  initial?: TunnelApiItem | null;
  onSaved: () => void;
  name: string;
  transport: "adaptive" | "tcp" | "kcp";
  shape: boolean;
  onReady: (save: () => Promise<boolean>, autoLayout: () => void) => void;
}) {
  const [servers, setServers] = useState<NodeApiItem[]>([]);
  const [serverQuery, setServerQuery] = useState("");
  const [nodes, setNodes] = useState<CanvasNode[]>([]);
  const [edges, setEdges] = useState<CanvasEdge[]>([]);
  const [error, setError] = useState("");
  const [drawing, setDrawing] = useState<{
    from: number;
    x: number;
    y: number;
  } | null>(null);
  const [draggingOver, setDraggingOver] = useState(false);
  const svgRef = useRef<SVGSVGElement | null>(null);

  useEffect(() => {
    void getNodeList().then((res) => setServers(res.data ?? []));
  }, []);

  // 编辑既有隧道:回填机器与连线
  useEffect(() => {
    if (!initial) {
      setNodes([]);
      setEdges([]);

      return;
    }
    void getNodeList().then((res) => {
      const byID = new Map((res.data ?? []).map((n) => [n.id, n]));
      const placed = new Map<number, CanvasNode>();
      const addNode = (nodeId: number, depth: number) => {
        if (nodeId <= 0 || placed.has(nodeId)) return;
        const srv = byID.get(nodeId);

        if (!srv) return;
        placed.set(nodeId, {
          id: nodeId,
          name: srv.name,
          region: srv.region ?? "",
          x: 120 + depth * COL_W,
          y: 60 + placed.size * ROW_H,
        });
      };

      const chainGroups = initial.chainNodes ?? [];

      chainGroups.forEach((group, i) =>
        group.forEach((hop) => addNode(hop.nodeId, i + 1)),
      );
      for (const hop of initial.inNodeId ?? []) addNode(hop.nodeId, 0);
      for (const hop of initial.outNodeId ?? [])
        addNode(hop.nodeId, chainGroups.length + 1);
      setNodes([...placed.values()]);
      // 层级全互联:入口 → 每级 → 落地,同级之间互不相连
      const newEdges: CanvasEdge[] = [];
      const levelsOf: number[][] = [
        (initial.inNodeId ?? []).map((h) => h.nodeId),
        ...chainGroups.map((g) => g.map((h) => h.nodeId)),
        (initial.outNodeId ?? []).map((h) => h.nodeId),
      ];

      for (let i = 0; i + 1 < levelsOf.length; i++) {
        for (const from of levelsOf[i]) {
          for (const to of levelsOf[i + 1]) {
            if (from > 0 && to > 0 && from !== to) newEdges.push({ from, to });
          }
        }
      }
      setEdges(newEdges);
    });
  }, [initial]);

  const filteredServers = useMemo(() => {
    const q = serverQuery.trim().toLowerCase();

    if (!q) return servers;

    return servers.filter((s) =>
      `${s.name} ${s.region ?? ""}`.toLowerCase().includes(q),
    );
  }, [servers, serverQuery]);

  // 结构判定:唯一入口(无入线)、唯一落地(无出线)、无环、全连通
  const structure = useMemo(() => {
    const inDeg = new Map<number, number>();
    const outDeg = new Map<number, number>();

    for (const n of nodes) {
      inDeg.set(n.id, 0);
      outDeg.set(n.id, 0);
    }
    for (const e of edges) {
      inDeg.set(e.to, (inDeg.get(e.to) ?? 0) + 1);
      outDeg.set(e.from, (outDeg.get(e.from) ?? 0) + 1);
    }
    const entries = nodes.filter((n) => (inDeg.get(n.id) ?? 0) === 0);
    const exits = nodes.filter((n) => (outDeg.get(n.id) ?? 0) === 0);
    const problems: string[] = [];

    if (nodes.length === 0) problems.push("把左侧的机器拖进来,第一台就是入口");
    if (nodes.length > 0 && entries.length !== 1)
      problems.push("有且只有一个入口(没有入线的机器)");
    if (nodes.length > 0 && exits.length === 0)
      problems.push("至少有一台落地(没有出线的机器,可多台负载)");
    if (nodes.length > 0 && entries.length === 1) {
      const adj = new Map<number, number[]>();

      for (const e of edges) {
        const l = adj.get(e.from) ?? [];

        l.push(e.to);
        adj.set(e.from, l);
      }
      const seen = new Set<number>();
      const queue = [entries[0].id];

      while (queue.length) {
        const cur = queue.shift()!;

        if (seen.has(cur)) continue;
        seen.add(cur);
        for (const t of adj.get(cur) ?? []) queue.push(t);
      }
      if (seen.size !== nodes.length)
        problems.push("有机器不在入口到落地的路径上(或连成了环)");
    }

    return { entries, exits, problems };
  }, [nodes, edges]);

  // 层级模型(与后端一致):chainNodes 每组 = 同一级的一组并行机器,
  // 级间全互联;入口/落地单独。levels[d] = 该深度的机器(不含入口/落地)。
  const levels = useMemo((): number[][] => {
    if (structure.entries.length !== 1 || structure.exits.length === 0)
      return [];
    const entry = structure.entries[0].id;
    const exitSet = new Set(structure.exits.map((n) => n.id));
    const adj = new Map<number, number[]>();

    for (const e of edges) {
      const l = adj.get(e.from) ?? [];

      l.push(e.to);
      adj.set(e.from, l);
    }
    // 最长路径深度(BFS)
    const depth = new Map<number, number>();
    const queue = [entry];

    depth.set(entry, 0);
    while (queue.length) {
      const cur = queue.shift()!;

      for (const t of adj.get(cur) ?? []) {
        const nd = (depth.get(cur) ?? 0) + 1;

        if ((depth.get(t) ?? -1) < nd) {
          depth.set(t, nd);
          queue.push(t);
        }
      }
    }
    const maxDepth = Math.max(...[...depth.values()], 0);
    const out: number[][] = [];

    for (let d = 1; d <= maxDepth; d++) {
      const lvl = nodes
        .filter((n) => (depth.get(n.id) ?? 0) === d && !exitSet.has(n.id))
        .map((n) => n.id)
        .sort((a, b) => a - b);

      if (lvl.length > 0) out.push(lvl);
    }

    return out;
  }, [nodes, edges, structure]);

  // 落地深度一致性:所有落地必须与最后一级同深(否则无法映射到层级模型)
  const exitDepthOK = useMemo(() => {
    if (structure.entries.length !== 1 || structure.exits.length === 0)
      return true;
    const entry = structure.entries[0].id;
    const adj = new Map<number, number[]>();

    for (const e of edges) {
      const l = adj.get(e.from) ?? [];

      l.push(e.to);
      adj.set(e.from, l);
    }
    const depth = new Map<number, number>();
    const queue = [entry];

    depth.set(entry, 0);
    while (queue.length) {
      const cur = queue.shift()!;

      for (const t of adj.get(cur) ?? []) {
        const nd = (depth.get(cur) ?? 0) + 1;

        if ((depth.get(t) ?? -1) < nd) {
          depth.set(t, nd);
          queue.push(t);
        }
      }
    }
    const exitDepths = structure.exits.map((n) => depth.get(n.id) ?? 0);
    const maxDepth = Math.max(...[...depth.values()], 0);

    return exitDepths.every((d) => d === maxDepth);
  }, [edges, structure]);

  const addServerToCanvas = (srv: NodeApiItem, x?: number, y?: number) => {
    if (nodes.some((n) => n.id === srv.id)) {
      toast.error("这台机器已经在画布上了");

      return;
    }
    setNodes((prev) => [
      ...prev,
      {
        id: srv.id,
        name: srv.name,
        region: srv.region ?? "",
        x: x ?? 120 + (prev.length % 4) * COL_W,
        y: y ?? 60 + Math.floor(prev.length / 4) * ROW_H,
      },
    ]);
  };

  // 自动排版:入口在最左,按深度分列,同级纵向排开
  const autoLayout = useCallback(() => {
    if (structure.entries.length !== 1) {
      toast.error("先连好链路(有且只有一个入口),再点自动排版");

      return;
    }
    const adj = new Map<number, number[]>();

    for (const e of edges) {
      const l = adj.get(e.from) ?? [];

      l.push(e.to);
      adj.set(e.from, l);
    }
    const depth = new Map<number, number>();
    const queue = [structure.entries[0].id];

    depth.set(structure.entries[0].id, 0);
    while (queue.length) {
      const cur = queue.shift()!;

      for (const t of adj.get(cur) ?? []) {
        const nd = (depth.get(cur) ?? 0) + 1;

        if ((depth.get(t) ?? -1) === -1 || (depth.get(t) ?? 0) < nd) {
          depth.set(t, nd);
          queue.push(t);
        }
      }
    }
    const byDepth = new Map<number, number[]>();

    for (const n of nodes) {
      const d = depth.get(n.id) ?? 0;
      const l = byDepth.get(d) ?? [];

      l.push(n.id);
      byDepth.set(d, l);
    }
    setNodes((prev) =>
      prev.map((n) => {
        const d = depth.get(n.id) ?? 0;
        const col = byDepth.get(d) ?? [];
        const row = col.indexOf(n.id);

        return { ...n, x: 120 + d * COL_W, y: 60 + row * ROW_H };
      }),
    );
  }, [nodes, edges, structure]);

  const svgPoint = (e: { clientX: number; clientY: number }) => {
    const rect = svgRef.current?.getBoundingClientRect();

    if (!rect) return { x: 0, y: 0 };

    return { x: e.clientX - rect.left, y: e.clientY - rect.top };
  };

  const startEdge = (fromID: number, e: React.PointerEvent) => {
    e.stopPropagation();
    const n = nodes.find((v) => v.id === fromID);

    if (!n) return;
    setDrawing({ from: fromID, x: n.x + NODE_W / 2, y: n.y });
  };

  const save = useCallback(async (): Promise<boolean> => {
    if (structure.problems.length > 0) {
      setError(structure.problems.join(";"));

      return false;
    }
    if (!exitDepthOK) {
      setError("所有落地必须连在最后一级(层级模型无法表达不同深度的落地)");

      return false;
    }
    if (!name.trim()) {
      setError("请先填写隧道名称");

      return false;
    }
    const entry = structure.entries[0];
    // 层级分组:chainNodes 每组 = 一级并行机器(与后端隧道模型一致)
    const chainNodes: TunnelChainNodePayload[][] = levels.map((lvl) =>
      lvl.map((id) => payloadNode(id)),
    );
    const payload = {
      id: initial?.id,
      name: name.trim(),
      // 类型必须显式传 2(入口→中转→落地 链式),后端缺省为 1,
      // 更新时会跳过出口/中转解析导致隧道只剩入口。
      type: 2,
      forwardMode: "agent" as const,
      transport,
      shape,
      inNodeId: [payloadNode(entry.id)],
      outNodeId: structure.exits.map((n) => payloadNode(n.id)),
      chainNodes,
    };

    setError("");
    try {
      const res = initial?.id
        ? await updateTunnel(payload)
        : await createTunnel(payload);

      if (res.code !== 0) throw new Error(res.msg || "保存失败");
      toast.success(initial?.id ? "已更新隧道" : "隧道已创建并下发");
      onSaved();

      return true;
    } catch (e) {
      setError(e instanceof Error ? e.message : "保存失败");

      return false;
    }
  }, [
    structure,
    exitDepthOK,
    levels,
    name,
    transport,
    shape,
    initial,
    onSaved,
  ]);

  // 暴露保存与自动排版给外层统一工具栏
  useEffect(() => {
    onReady(save, autoLayout);
  }, [onReady, save, autoLayout]);

  const onDrop = (e: React.DragEvent) => {
    e.preventDefault();
    const id = Number(e.dataTransfer.getData("text/plain"));
    const srv = servers.find((s) => s.id === id);

    if (!srv) return;
    const p = svgPoint(e);

    addServerToCanvas(srv, p.x, p.y);
  };

  const drawNode = (n: CanvasNode) => {
    const isEntry = structure.entries.some((v) => v.id === n.id);
    const isExit = structure.exits.some((v) => v.id === n.id);

    return (
      <g
        key={n.id}
        className="cursor-grab"
        style={{ animation: "fadePop 0.3s ease-out" }}
        transform={`translate(${n.x}, ${n.y})`}
        onPointerDown={(e) => {
          const start = svgPoint(e);
          const origin = { x: n.x, y: n.y };
          const move = (ev: PointerEvent) => {
            const rect = svgRef.current?.getBoundingClientRect();

            if (!rect) return;
            const p = { x: ev.clientX - rect.left, y: ev.clientY - rect.top };

            setNodes((prev) =>
              prev.map((v) =>
                v.id === n.id
                  ? {
                      ...v,
                      x: origin.x + p.x - start.x,
                      y: origin.y + p.y - start.y,
                    }
                  : v,
              ),
            );
          };
          const up = () => {
            window.removeEventListener("pointermove", move);
            window.removeEventListener("pointerup", up);
          };

          window.addEventListener("pointermove", move);
          window.addEventListener("pointerup", up);
        }}
      >
        <rect
          fill="var(--card, #fff)"
          height={NODE_H}
          rx={12}
          stroke={
            isEntry ? "#f472b6" : isExit ? "#22c55e" : "var(--border, #e5e7eb)"
          }
          strokeDasharray={isEntry ? "6 4" : undefined}
          strokeWidth={1.5}
          width={NODE_W}
          x={-NODE_W / 2}
          y={-NODE_H / 2}
        />
        <text
          className="fill-foreground text-[13px] font-medium"
          textAnchor="middle"
          y={-12}
        >
          {n.name}
        </text>
        <text
          className="fill-muted-foreground text-[11px]"
          textAnchor="middle"
          y={8}
        >
          {isEntry ? "入口" : isExit ? "落地" : n.region || "中转"}
        </text>
        <text className="fill-slate-400 text-[10px]" textAnchor="middle" y={24}>
          {isEntry ? "没有入线" : isExit ? "没有出线" : "中转"}
        </text>
        <circle
          cx={NODE_W / 2}
          cy={0}
          fill="#94a3b8"
          r={6}
          onPointerDown={(e) => startEdge(n.id, e)}
        />
        <circle
          cx={-NODE_W / 2 - 8}
          cy={-NODE_H / 2 - 8}
          fill="#ef4444"
          r={8}
          onPointerDown={(e) => {
            e.stopPropagation();
            setNodes((prev) => prev.filter((v) => v.id !== n.id));
            setEdges((prev) =>
              prev.filter((v) => v.from !== n.id && v.to !== n.id),
            );
          }}
        >
          <title>移除</title>
        </circle>
      </g>
    );
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      {error && (
        <Alert className="py-2" color="danger">
          {error}
        </Alert>
      )}
      {structure.problems.length > 0 && nodes.length > 0 && (
        <Alert className="py-2" color="warning">
          {structure.problems.join(";")}
        </Alert>
      )}

      <div className="flex min-h-0 flex-1 gap-3">
        {/* 左侧服务器列表 */}
        <div className="flex w-60 flex-col gap-2 overflow-hidden rounded-lg border border-border p-3">
          <p className="text-sm font-medium">服务器</p>
          <Input
            placeholder="搜索服务器"
            size="sm"
            value={serverQuery}
            onChange={(e) => setServerQuery(e.target.value)}
          />
          <div className="min-h-0 flex-1 overflow-auto">
            {filteredServers.map((s) => (
              <button
                key={s.id}
                draggable
                className="mb-1.5 block w-full cursor-grab rounded-lg border border-border bg-default-50 px-2.5 py-2 text-left shadow-xs transition-all hover:-translate-y-px hover:border-primary/40 hover:shadow-md active:cursor-grabbing"
                type="button"
                onClick={() => addServerToCanvas(s)}
                onDragStart={(e) => {
                  e.dataTransfer.setData("text/plain", String(s.id));
                  e.dataTransfer.effectAllowed = "copy";
                }}
              >
                <span className="flex items-center gap-2">
                  <span
                    className={`inline-block size-2.5 shrink-0 rounded-full ${s.status === 1 ? "bg-emerald-500" : "bg-red-500"}`}
                  />
                  <span className="min-w-0">
                    <span className="block truncate text-sm font-medium">
                      {s.name}
                    </span>
                    <span className="block truncate text-[11px] text-muted-foreground">
                      {s.region || "未标注地区"}
                    </span>
                  </span>
                </span>
              </button>
            ))}
            {filteredServers.length === 0 && (
              <p className="text-xs text-muted-foreground">没有匹配的服务器</p>
            )}
          </div>
          <p className="text-[11px] text-muted-foreground">
            拖入或点击添加;从机器右缘圆点拉线到下一台
          </p>
        </div>

        {/* 画布 */}
        <div
          className="relative min-h-0 flex-1 overflow-auto rounded-lg border border-border"
          onDragLeave={() => setDraggingOver(false)}
          onDragOver={(e) => {
            e.preventDefault();
            setDraggingOver(true);
          }}
          onDrop={(e) => {
            setDraggingOver(false);
            onDrop(e);
          }}
        >
          <style>{`
            @keyframes fadePop {
              from { opacity: 0; }
              to { opacity: 1; }
            }
          `}</style>
          {draggingOver && (
            <div className="pointer-events-none absolute inset-3 z-10 flex items-center justify-center rounded-xl border-2 border-dashed border-primary/60 bg-primary/5">
              <span className="text-sm font-medium text-primary">
                释放到画布,加入链路
              </span>
            </div>
          )}
          <svg
            ref={svgRef}
            className="block h-full w-full"
            onDragOver={(e) => e.preventDefault()}
            onDrop={onDrop}
            onPointerMove={(e) => {
              if (drawing) {
                const p = svgPoint(e);

                setDrawing({ ...drawing, x: p.x, y: p.y });
              }
            }}
            onPointerUp={(e) => {
              if (!drawing) return;
              setDrawing(null);
              const p = svgPoint(e);
              const target = nodes.find(
                (n) =>
                  Math.hypot(p.x - n.x, p.y - n.y) < 120 &&
                  n.id !== drawing.from,
              );

              if (target) {
                setEdges((prev) =>
                  prev.some(
                    (v) => v.from === drawing.from && v.to === target.id,
                  )
                    ? prev
                    : [...prev, { from: drawing.from, to: target.id }],
                );
              }
            }}
          >
            {edges.map((e, i) => {
              const from = nodes.find((n) => n.id === e.from);
              const to = nodes.find((n) => n.id === e.to);

              if (!from || !to) return null;
              const x1 = from.x + NODE_W / 2;
              const x2 = to.x - NODE_W / 2;
              const bend = Math.max(40, (x2 - x1) / 2);

              return (
                <g
                  key={`${e.from}-${e.to}-${i}`}
                  className="cursor-pointer"
                  onClick={() =>
                    setEdges((prev) => prev.filter((v) => v !== e))
                  }
                >
                  <path
                    d={`M ${x1} ${from.y} C ${x1 + bend} ${from.y}, ${x2 - bend} ${to.y}, ${x2} ${to.y}`}
                    fill="none"
                    stroke="#94a3b8"
                    strokeWidth={2}
                  />
                  <title>点击删除连线</title>
                </g>
              );
            })}
            {drawing &&
              (() => {
                const from = nodes.find((n) => n.id === drawing.from);

                if (!from) return null;
                const x1 = from.x + NODE_W / 2;
                const bend = Math.max(40, (drawing.x - x1) / 2);

                return (
                  <path
                    d={`M ${x1} ${from.y} C ${x1 + bend} ${from.y}, ${drawing.x - bend} ${drawing.y}, ${drawing.x} ${drawing.y}`}
                    fill="none"
                    stroke="#f472b6"
                    strokeDasharray="4 3"
                    strokeWidth={2}
                  />
                );
              })()}
            {nodes.map(drawNode)}
          </svg>
        </div>
      </div>
    </div>
  );
}

/** 画布 Tab 主视图:隧道选择/新建 + 编辑器与线路视角切换 + 质量抽屉。 */
export function CanvasView() {
  const [viewMode, setViewMode] = useState<"canvas" | "lines">("canvas");
  const [tunnels, setTunnels] = useState<TunnelApiItem[]>([]);
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [qualityId, setQualityId] = useState<number | null>(null);
  const [editorKey, setEditorKey] = useState(0);
  const [name, setName] = useState("");
  const [transport, setTransport] = useState<"adaptive" | "tcp" | "kcp">(
    "adaptive",
  );
  const [shape, setShape] = useState(false);
  const [saving, setSaving] = useState(false);
  const saveRef = useRef<() => Promise<boolean>>(async () => false);
  const autoLayoutRef = useRef<() => void>(() => {});

  const reloadTunnels = useCallback(async () => {
    try {
      const res = await getTunnelList();

      setTunnels(res.data ?? []);
    } catch {
      // 静默
    }
  }, []);

  useEffect(() => {
    void reloadTunnels();
  }, [reloadTunnels]);

  const selected = tunnels.find((t) => t.id === selectedId) ?? null;

  const pickTunnel = (id: number | null) => {
    setSelectedId(id);
    if (id === null) {
      setName("");
      setTransport("adaptive");
      setShape(false);
    } else {
      const t = tunnels.find((x) => x.id === id);

      if (t) {
        setName(t.name ?? "");
        setTransport(t.transport ?? "adaptive");
        setShape(t.shape ?? false);
      }
    }
    setEditorKey((k) => k + 1);
  };

  return (
    <div className="flex flex-col gap-3">
      {/* 第一行:视图/隧道选择与操作(不换行,窄屏横向滚动) */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex shrink-0 gap-1 rounded-md border border-border p-0.5">
          {(
            [
              ["canvas", "画布"],
              ["lines", "线路"],
            ] as const
          ).map(([key, label]) => (
            <button
              key={key}
              className={`rounded px-2.5 py-1 text-xs ${
                viewMode === key
                  ? "bg-primary text-primary-foreground"
                  : "text-muted-foreground hover:bg-default-100"
              }`}
              type="button"
              onClick={() => setViewMode(key)}
            >
              {label}
            </button>
          ))}
        </div>
        {viewMode === "canvas" && (
          <>
            <div className="w-56 shrink-0">
              <Select
                aria-label="编辑隧道"
                placeholder="＋ 新建隧道"
                selectedKeys={selectedId ? [String(selectedId)] : ["__new__"]}
                selectionMode="multiple"
                size="sm"
                variant="bordered"
                onSelectionChange={(keys) => {
                  const list = Array.from(keys);

                  if (list.length === 0) return;
                  const key = String(list[list.length - 1]);

                  pickTunnel(key === "__new__" ? null : Number(key));
                }}
              >
                <SelectItem key="__new__">＋ 新建隧道</SelectItem>
                {tunnels.map((t) => (
                  <SelectItem key={String(t.id)} textValue={t.name}>
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate">{t.name}</span>
                      <Chip
                        color={t.status === 1 ? "success" : "default"}
                        size="sm"
                        variant="flat"
                      >
                        {t.status === 1 ? "启用" : "暂停"}
                      </Chip>
                    </div>
                  </SelectItem>
                ))}
              </Select>
            </div>
            <Button
              className="shrink-0"
              isDisabled={!selectedId}
              size="sm"
              variant="bordered"
              onPress={() => selectedId && setQualityId(selectedId)}
            >
              质量
            </Button>
            <Button
              className="shrink-0"
              size="sm"
              variant="bordered"
              onPress={() => autoLayoutRef.current()}
            >
              自动排版
            </Button>
            <div className="min-w-4 flex-1" />
            <Button
              className="shrink-0"
              color="primary"
              isDisabled={saving}
              size="sm"
              onPress={async () => {
                setSaving(true);
                try {
                  await saveRef.current();
                } finally {
                  setSaving(false);
                }
              }}
            >
              {selectedId ? "保存修改" : "新建隧道"}
            </Button>
          </>
        )}
      </div>

      {/* 第二行:隧道表单(固定三列网格,不再随宽度乱换行) */}
      {viewMode === "canvas" && (
        <div className="grid grid-cols-[12rem_10rem_10rem] items-start gap-2">
          <div>
            <Input
              label="隧道名称"
              placeholder="请输入隧道名称"
              size="sm"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div>
            <Select
              label="传输"
              selectedKeys={[transport]}
              selectionMode="multiple"
              size="sm"
              variant="bordered"
              onSelectionChange={(keys) => {
                const list = Array.from(keys);

                if (list.length === 0) return;
                setTransport(
                  String(list[list.length - 1]) as "tcp" | "kcp" | "adaptive",
                );
              }}
            >
              <SelectItem key="adaptive">自适应(推荐)</SelectItem>
              <SelectItem key="tcp">仅 TCP</SelectItem>
              <SelectItem key="kcp">仅 KCP</SelectItem>
            </Select>
          </div>
          <div className="w-40">
            <Select
              description="包长填充+恒速整形,隐藏流量特征(轻微带宽开销)"
              label="流量整形"
              selectedKeys={[shape ? "on" : "off"]}
              selectionMode="multiple"
              size="sm"
              variant="bordered"
              onSelectionChange={(keys) => {
                const list = Array.from(keys);

                if (list.length === 0) return;
                setShape(String(list[list.length - 1]) === "on");
              }}
            >
              <SelectItem key="on">开启</SelectItem>
              <SelectItem key="off">关闭</SelectItem>
            </Select>
          </div>
        </div>
      )}

      {viewMode === "lines" ? (
        <LinesView />
      ) : (
        <div className="flex min-h-[calc(100vh-320px)] flex-col">
          <TunnelCanvas
            key={`${editorKey}-${selectedId ?? "new"}`}
            initial={selected}
            name={name}
            shape={shape}
            transport={transport}
            onReady={(save, autoLayout) => {
              saveRef.current = save;
              autoLayoutRef.current = autoLayout;
            }}
            onSaved={() => {
              void reloadTunnels();
            }}
          />
        </div>
      )}

      <Modal
        isOpen={qualityId !== null}
        size="4xl"
        onOpenChange={(open) => !open && setQualityId(null)}
      >
        {qualityId !== null && (
          <div className="max-h-[80vh] overflow-auto p-4">
            <TunnelMonitorView tunnelId={qualityId} />
          </div>
        )}
      </Modal>
    </div>
  );
}
