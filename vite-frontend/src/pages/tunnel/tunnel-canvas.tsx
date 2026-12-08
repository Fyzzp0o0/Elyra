import type {
  NodeApiItem,
  TunnelApiItem,
  TunnelChainNodePayload,
} from "@/api/types";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";
import {
  Background,
  Controls,
  Handle,
  MiniMap,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Connection,
  type Edge,
  type EdgeChangeset,
  type Node,
  type NodeChangeset,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";

import { createTunnel, getNodeList, getTunnelList, updateTunnel } from "@/api";
import { TunnelMonitorView } from "@/components/lazy-charts";
import { LinesView } from "@/pages/relay-lines";
import { Alert } from "@/shadcn-bridge/heroui/alert";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Modal } from "@/shadcn-bridge/heroui/modal";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";

type MachineData = {
  name: string;
  region: string;
  isEntry: boolean;
  isExit: boolean;
};
type MachineNode = Node<MachineData, "machine">;
type MachineEdge = Edge;

const COL_W = 250;
const ROW_H = 130;

function payloadNode(nodeId: number): TunnelChainNodePayload {
  return { nodeId, protocol: "elyrax", strategy: "round" };
}

const nid = (nodeId: number) => String(nodeId);
const num = (id: string) => Number(id);

/** 画布机器卡片(React Flow 自定义节点)。 */
function MachineNodeCard({ id, data }: NodeProps<MachineNode>) {
  const { deleteElements, getEdges } = useReactFlow<MachineNode, MachineEdge>();

  return (
    <div
      className="relative w-[172px] rounded-xl border bg-card px-3 py-2 shadow-sm"
      style={{
        animation: "fadePop 0.3s ease-out",
        borderColor: data.isEntry
          ? "#f472b6"
          : data.isExit
            ? "#22c55e"
            : "var(--border, #e5e7eb)",
        borderStyle: data.isEntry ? "dashed" : "solid",
      }}
    >
      <Handle
        className="!size-3 !border-2 !border-card !bg-slate-400"
        position={Position.Right}
        type="source"
      />
      <Handle
        className="!size-3 !border-2 !border-card !bg-slate-300"
        position={Position.Left}
        type="target"
      />
      <div className="truncate text-[13px] font-medium" title={data.name}>
        {data.name}
      </div>
      <div className="truncate text-[11px] text-muted-foreground">
        {data.isEntry ? "入口" : data.isExit ? "落地" : data.region || "中转"}
      </div>
      <div className="text-[10px] text-slate-400">
        {data.isEntry ? "没有入线" : data.isExit ? "没有出线" : "中转"}
      </div>
      <button
        aria-label="移除"
        className="absolute -left-2.5 -top-2.5 flex size-5 items-center justify-center rounded-full bg-red-500 text-[10px] font-bold text-white shadow-sm"
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          const connected = getEdges().filter(
            (edge) => edge.source === id || edge.target === id,
          );

          void deleteElements({ nodes: [{ id }], edges: connected });
        }}
      >
        ×
      </button>
    </div>
  );
}

/**
 * TunnelCanvas — 画布建链编辑器,交互层基于 React Flow(xyflow,MIT):
 * 左侧拖入机器,第一台即入口;从机器右缘拖线连下一台,同级多台
 * 拉多条线 = 并行负载;无出线的机器是落地(可多台)。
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
  const [nodes, setNodes] = useState<MachineNode[]>([]);
  const [edges, setEdges] = useState<MachineEdge[]>([]);
  const [error, setError] = useState("");
  const [draggingOver, setDraggingOver] = useState(false);

  useEffect(() => {
    void getNodeList().then((res) => setServers(res.data ?? []));
  }, []);

  // 编辑既有隧道:回填机器与连线(层级全互联)
  useEffect(() => {
    if (!initial) {
      setNodes([]);
      setEdges([]);

      return;
    }
    void getNodeList().then((res) => {
      const byID = new Map((res.data ?? []).map((n) => [n.id, n]));
      const placed = new Map<number, MachineNode>();
      const addNode = (nodeId: number, depth: number) => {
        if (nodeId <= 0 || placed.has(nodeId)) return;
        const srv = byID.get(nodeId);

        if (!srv) return;
        placed.set(nodeId, {
          id: nid(nodeId),
          type: "machine",
          position: { x: 100 + depth * COL_W, y: 50 + placed.size * ROW_H },
          data: {
            name: srv.name,
            region: srv.region ?? "",
            isEntry: false,
            isExit: false,
          },
        });
      };
      const chainGroups = initial.chainNodes ?? [];

      chainGroups.forEach((group, i) =>
        group.forEach((hop) => addNode(hop.nodeId, i + 1)),
      );
      for (const hop of initial.inNodeId ?? []) addNode(hop.nodeId, 0);
      for (const hop of initial.outNodeId ?? [])
        addNode(hop.nodeId, chainGroups.length + 1);

      const levelsOf: number[][] = [
        (initial.inNodeId ?? []).map((h) => h.nodeId),
        ...chainGroups.map((g) => g.map((h) => h.nodeId)),
        (initial.outNodeId ?? []).map((h) => h.nodeId),
      ];
      const newEdges: MachineEdge[] = [];

      for (let i = 0; i + 1 < levelsOf.length; i++) {
        for (const from of levelsOf[i]) {
          for (const to of levelsOf[i + 1]) {
            if (from > 0 && to > 0 && from !== to) {
              newEdges.push({
                id: `e${from}-${to}`,
                source: nid(from),
                target: nid(to),
              });
            }
          }
        }
      }
      setNodes([...placed.values()]);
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

  // 入口/落地与结构判定(入口=无入线;落地=无出线)
  const structure = useMemo(() => {
    const inDeg = new Map<string, number>();
    const outDeg = new Map<string, number>();

    for (const n of nodes) {
      inDeg.set(n.id, 0);
      outDeg.set(n.id, 0);
    }
    for (const e of edges) {
      inDeg.set(e.target, (inDeg.get(e.target) ?? 0) + 1);
      outDeg.set(e.source, (outDeg.get(e.source) ?? 0) + 1);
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
      const adj = new Map<string, string[]>();

      for (const e of edges) {
        const l = adj.get(e.source) ?? [];

        l.push(e.target);
        adj.set(e.source, l);
      }
      const seen = new Set<string>();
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

  // 深度计算(入口出发最长路径)
  const depthMap = useMemo(() => {
    const map = new Map<string, number>();

    if (structure.entries.length !== 1) return map;
    const adj = new Map<string, string[]>();

    for (const e of edges) {
      const l = adj.get(e.source) ?? [];

      l.push(e.target);
      adj.set(e.source, l);
    }
    const queue = [structure.entries[0].id];

    map.set(structure.entries[0].id, 0);
    while (queue.length) {
      const cur = queue.shift()!;

      for (const t of adj.get(cur) ?? []) {
        const nd = (map.get(cur) ?? 0) + 1;

        if ((map.get(t) ?? -1) < nd) {
          map.set(t, nd);
          queue.push(t);
        }
      }
    }

    return map;
  }, [edges, structure]);

  const exitSet = useMemo(
    () => new Set(structure.exits.map((n) => n.id)),
    [structure],
  );

  // 层级分组(与后端一致):chainNodes 每组 = 一级并行机器
  const levels = useMemo((): number[][] => {
    if (structure.entries.length !== 1 || structure.exits.length === 0)
      return [];
    const maxDepth = Math.max(...[...depthMap.values()], 0);
    const out: number[][] = [];

    for (let d = 1; d <= maxDepth; d++) {
      const lvl = nodes
        .filter((n) => (depthMap.get(n.id) ?? 0) === d && !exitSet.has(n.id))
        .map((n) => num(n.id))
        .sort((a, b) => a - b);

      if (lvl.length > 0) out.push(lvl);
    }

    return out;
  }, [nodes, depthMap, exitSet, structure]);

  // 落地必须都在最后一级
  const exitDepthOK = useMemo(() => {
    if (structure.exits.length === 0 || structure.entries.length !== 1)
      return true;
    const maxDepth = Math.max(...[...depthMap.values()], 0);

    return structure.exits.every((n) => (depthMap.get(n.id) ?? 0) === maxDepth);
  }, [structure, depthMap]);

  // 连线校验:禁止自连/重复/成环
  const isValidConnection = useCallback(
    (conn: MachineEdge | Connection): boolean => {
      if (!conn.source || !conn.target || conn.source === conn.target)
        return false;
      if (
        edges.some((e) => e.source === conn.source && e.target === conn.target)
      ) {
        toast.error("这台已经连过了");

        return false;
      }
      const adj = new Map<string, string[]>();

      for (const e of edges) {
        const l = adj.get(e.source) ?? [];

        l.push(e.target);
        adj.set(e.source, l);
      }
      const queue = [conn.target];
      const seen = new Set<string>();

      while (queue.length) {
        const cur = queue.shift()!;

        if (seen.has(cur)) continue;
        seen.add(cur);
        if (cur === conn.source) {
          toast.error("这样会连成环");

          return false;
        }
        for (const t of adj.get(cur) ?? []) queue.push(t);
      }

      return true;
    },
    [edges],
  );

  const onConnect = useCallback(
    (conn: Connection) => {
      if (!isValidConnection(conn)) return;
      const newEdge: MachineEdge = {
        id: `e${conn.source!}-${conn.target!}`,
        source: conn.source!,
        target: conn.target!,
      };

      setEdges((prev) => [...prev, newEdge]);
    },
    [isValidConnection],
  );

  const addServerAt = (
    srv: NodeApiItem,
    position: { x: number; y: number },
  ) => {
    if (nodes.some((n) => num(n.id) === srv.id)) {
      toast.error("这台机器已经在画布上了");

      return;
    }
    setNodes((prev) => [
      ...prev,
      {
        id: nid(srv.id),
        type: "machine",
        position,
        data: {
          name: srv.name,
          region: srv.region ?? "",
          isEntry: false,
          isExit: false,
        },
      },
    ]);
  };

  const addServerToCanvas = (srv: NodeApiItem) => {
    addServerAt(srv, {
      x: 100 + (nodes.length % 4) * COL_W,
      y: 50 + Math.floor(nodes.length / 4) * ROW_H,
    });
  };

  // 自动排版:入口在最左,按深度分列
  const autoLayout = useCallback(() => {
    if (structure.entries.length !== 1) {
      toast.error("先连好链路(有且只有一个入口),再点自动排版");

      return;
    }
    const byDepth = new Map<number, string[]>();

    for (const n of nodes) {
      const d = depthMap.get(n.id) ?? 0;
      const l = byDepth.get(d) ?? [];

      l.push(n.id);
      byDepth.set(d, l);
    }
    setNodes((prev) =>
      prev.map((n) => {
        const d = depthMap.get(n.id) ?? 0;
        const col = byDepth.get(d) ?? [];
        const row = col.indexOf(n.id);

        return {
          ...n,
          position: { x: 100 + d * COL_W, y: 50 + row * ROW_H },
        };
      }),
    );
  }, [nodes, depthMap, structure]);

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
    const chainNodes: TunnelChainNodePayload[][] = levels.map((lvl) =>
      lvl.map((id) => payloadNode(id)),
    );
    const payload = {
      id: initial?.id,
      name: name.trim(),
      // 类型必须显式传 2(链式隧道),后端缺省为 1 会清掉出口/中转
      type: 2,
      forwardMode: "agent" as const,
      transport,
      shape,
      inNodeId: [payloadNode(num(entry.id))],
      outNodeId: structure.exits.map((n) => payloadNode(num(n.id))),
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

  useEffect(() => {
    onReady(save, autoLayout);
  }, [onReady, save, autoLayout]);

  // 卡片数据(入口/落地标注)随结构刷新
  const renderNodes = useMemo<MachineNode[]>(
    () =>
      nodes.map((n) => ({
        ...n,
        data: {
          ...n.data,
          isEntry: structure.entries.some((v) => v.id === n.id),
          isExit: structure.exits.some((v) => v.id === n.id),
        },
      })),
    [nodes, structure],
  );

  // v13 不再导出 applyNodeChanges/applyEdgeChanges,自行处理三类变更
  const onNodesChange = useCallback((changes: NodeChangeset<MachineNode>) => {
    setNodes((prev) => {
      const next = prev.map((n) => ({ ...n }));

      for (const c of changes) {
        const n = next.find((x) => x.id === c.id);

        if (!n) continue;
        if (c.type === "position" && c.position) n.position = c.position;
        else if (c.type === "select" && c.selected !== undefined)
          n.selected = c.selected;
        else if (c.type === "remove") {
          const i = next.findIndex((x) => x.id === c.id);

          if (i >= 0) next.splice(i, 1);
        }
      }

      return next;
    });
  }, []);
  const onEdgesChange = useCallback((changes: EdgeChangeset<MachineEdge>) => {
    setEdges((prev) => {
      const next = prev.map((e) => ({ ...e }));

      for (const c of changes) {
        const e = next.find((x) => x.id === c.id);

        if (!e) continue;
        if (c.type === "select" && c.selected !== undefined)
          e.selected = c.selected;
        else if (c.type === "remove") {
          const i = next.findIndex((x) => x.id === c.id);

          if (i >= 0) next.splice(i, 1);
        }
      }

      return next;
    });
  }, []);

  const nodeTypes = useMemo(() => ({ machine: MachineNodeCard }), []);

  return (
    <ReactFlowProvider>
      <FlowInner
        addServerAt={addServerAt}
        draggingOver={draggingOver}
        edges={edges}
        error={error}
        filteredServers={filteredServers}
        isValidConnection={isValidConnection}
        nodeTypes={nodeTypes}
        nodes={renderNodes}
        problems={structure.problems}
        serverQuery={serverQuery}
        servers={servers}
        setDraggingOver={setDraggingOver}
        setServerQuery={setServerQuery}
        onAddServer={addServerToCanvas}
        onConnect={onConnect}
        onEdgesChange={onEdgesChange}
        onNodesChange={onNodesChange}
      />
    </ReactFlowProvider>
  );
}

/** 内层组件(在 ReactFlowProvider 内,可使用 useReactFlow)。 */
function FlowInner(props: {
  nodes: MachineNode[];
  edges: MachineEdge[];
  servers: NodeApiItem[];
  filteredServers: NodeApiItem[];
  serverQuery: string;
  setServerQuery: (v: string) => void;
  onAddServer: (srv: NodeApiItem) => void;
  addServerAt: (srv: NodeApiItem, position: { x: number; y: number }) => void;
  onConnect: (conn: Connection) => void;
  onNodesChange: (changes: NodeChangeset<MachineNode>) => void;
  onEdgesChange: (changes: EdgeChangeset<MachineEdge>) => void;
  isValidConnection: (conn: MachineEdge | Connection) => boolean;
  nodeTypes: Record<string, React.ComponentType<NodeProps<MachineNode>>>;
  problems: string[];
  error: string;
  draggingOver: boolean;
  setDraggingOver: (v: boolean) => void;
}) {
  const { screenToFlowPosition, deleteElements } = useReactFlow();

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      {props.error && (
        <Alert className="py-2" color="danger">
          {props.error}
        </Alert>
      )}
      {props.problems.length > 0 && props.nodes.length > 0 && (
        <Alert className="py-2" color="warning">
          {props.problems.join(";")}
        </Alert>
      )}

      <div className="flex min-h-0 flex-1 gap-3">
        {/* 左侧服务器列表 */}
        <div className="flex w-60 flex-col gap-2 overflow-hidden rounded-lg border border-border p-3">
          <p className="text-sm font-medium">服务器</p>
          <Input
            placeholder="搜索服务器"
            size="sm"
            value={props.serverQuery}
            onChange={(e) => props.setServerQuery(e.target.value)}
          />
          <div className="min-h-0 flex-1 overflow-auto">
            {props.filteredServers.map((s) => (
              <button
                key={s.id}
                draggable
                className="mb-1.5 block w-full cursor-grab rounded-lg border border-border bg-default-50 px-2.5 py-2 text-left shadow-xs transition-all hover:-translate-y-px hover:border-primary/40 hover:shadow-md active:cursor-grabbing"
                type="button"
                onClick={() => props.onAddServer(s)}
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
            {props.filteredServers.length === 0 && (
              <p className="text-xs text-muted-foreground">没有匹配的服务器</p>
            )}
          </div>
          <p className="text-[11px] text-muted-foreground">
            拖入或点击添加;从机器右缘圆点拉线到下一台
          </p>
        </div>

        {/* 画布 */}
        <div
          className="relative min-h-0 flex-1 overflow-hidden rounded-lg border border-border"
          onDragLeave={() => props.setDraggingOver(false)}
          onDragOver={(e) => {
            e.preventDefault();
            props.setDraggingOver(true);
          }}
          onDrop={(e) => {
            e.preventDefault();
            props.setDraggingOver(false);
            const id = Number(e.dataTransfer.getData("text/plain"));
            const srv = props.servers.find((s) => s.id === id);

            if (!srv) return;
            const position = screenToFlowPosition({
              x: e.clientX,
              y: e.clientY,
            });

            props.addServerAt(srv, position);
          }}
        >
          <style>{`
            @keyframes fadePop {
              from { opacity: 0; }
              to { opacity: 1; }
            }
          `}</style>
          {props.draggingOver && (
            <div className="pointer-events-none absolute inset-3 z-10 flex items-center justify-center rounded-xl border-2 border-dashed border-primary/60 bg-primary/5">
              <span className="text-sm font-medium text-primary">
                释放到画布,加入链路
              </span>
            </div>
          )}
          <ReactFlow
            fitView
            connectionLineStyle={{ stroke: "#f472b6", strokeWidth: 2 }}
            defaultEdgeOptions={{ style: { strokeWidth: 2 } }}
            edges={props.edges}
            isValidConnection={props.isValidConnection}
            nodeTypes={props.nodeTypes}
            nodes={props.nodes}
            onConnect={props.onConnect}
            onEdgeClick={(_, edge) => {
              void deleteElements({ edges: [edge] });
            }}
            onEdgesChange={props.onEdgesChange}
            onNodesChange={props.onNodesChange}
          >
            <Background gap={20} size={1} />
            <Controls />
            <MiniMap pannable zoomable />
          </ReactFlow>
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
