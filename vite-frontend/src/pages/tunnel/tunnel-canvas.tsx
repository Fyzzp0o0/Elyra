import type {
  NodeApiItem,
  TunnelApiItem,
  TunnelChainNodePayload,
} from "@/api/types";

import { useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";

import { Alert } from "@/shadcn-bridge/heroui/alert";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Switch } from "@/shadcn-bridge/heroui/switch";
import {
  createTunnel,
  getNodeList,
  getTopologyLinks,
  saveTopologyLinks,
  updateTunnel,
} from "@/api";

/** 画布上的服务器卡片(可自由摆放)。 */
interface CanvasNode {
  id: number;
  name: string;
  region: string;
  serverIp: string;
  port: number;
  x: number;
  y: number;
}

interface CanvasEdge {
  from: number;
  to: number;
}

const NODE_W = 168;
const NODE_H = 64;

function payloadNode(nodeId: number): TunnelChainNodePayload {
  return { nodeId, protocol: "elyrax", strategy: "round" };
}

/**
 * TunnelCanvas — 画布建链编辑器:左侧拖入服务器,拉线组成
 * 用户 → 入口 → 中转(可多台并行)→ 落地,保存即创建/更新隧道。
 * 后端零改动:载荷映射到现有 inNodeId/outNodeId/chainNodes。
 */
export function TunnelCanvas({
  initial,
  onSaved,
  onCancel,
}: {
  initial?: TunnelApiItem | null;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const [servers, setServers] = useState<NodeApiItem[]>([]);
  const [serverQuery, setServerQuery] = useState("");
  const [nodes, setNodes] = useState<CanvasNode[]>([]);
  const [edges, setEdges] = useState<CanvasEdge[]>([]);
  const [name, setName] = useState(initial?.name ?? "");
  const [transport, setTransport] = useState<"adaptive" | "tcp" | "kcp">(
    initial?.transport ?? "tcp",
  );
  const [shape, setShape] = useState(initial?.shape ?? false);
  const [saving, setSaving] = useState(false);
  const [drawing, setDrawing] = useState<{
    from: number;
    x: number;
    y: number;
  } | null>(null);
  const [error, setError] = useState("");
  const svgRef = useRef<SVGSVGElement | null>(null);

  // 服务器列表
  useEffect(() => {
    void getNodeList().then((res) => setServers(res.data ?? []));
  }, []);

  // 编辑既有隧道:回填节点与连线
  useEffect(() => {
    if (!initial) return;
    void getNodeList().then((res) => {
      const list = res.data ?? [];
      const byID = new Map(list.map((n) => [n.id, n]));
      const placed = new Map<number, CanvasNode>();
      const addNode = (nodeId: number, depth: number) => {
        if (nodeId <= 0 || placed.has(nodeId)) return;
        const srv = byID.get(nodeId);

        if (!srv) return;
        const y = 60 + placed.size * 110;

        placed.set(nodeId, {
          id: nodeId,
          name: srv.name,
          region: srv.region ?? "",
          serverIp: String(srv.serverIp ?? ""),
          port: Number(srv.port ?? 0),
          x: 140 + depth * 260,
          y,
        });
      };

      for (const chain of initial.chainNodes ?? []) {
        chain.forEach((hop, i) => addNode(hop.nodeId, i + 1));
      }
      for (const hop of initial.inNodeId ?? []) addNode(hop.nodeId, 0);
      for (const hop of initial.outNodeId ?? []) addNode(hop.nodeId, 1);
      setNodes([...placed.values()]);
      const newEdges: CanvasEdge[] = [];
      const addEdge = (from: number, to: number) => {
        if (from > 0 && to > 0 && from !== to) {
          newEdges.push({ from, to });
        }
      };

      for (const chain of initial.chainNodes ?? []) {
        const entry = initial.inNodeId?.[0]?.nodeId ?? 0;
        const exit = initial.outNodeId?.[0]?.nodeId ?? 0;
        const path = [entry, ...chain.map((h) => h.nodeId), exit].filter(
          (v) => v > 0,
        );

        for (let i = 0; i + 1 < path.length; i++) addEdge(path[i], path[i + 1]);
      }
      setEdges(newEdges);
    });
  }, [initial]);

  const filteredServers = useMemo(() => {
    const q = serverQuery.trim().toLowerCase();

    if (!q) return servers;

    return servers.filter((s) =>
      `${s.name} ${s.region ?? ""} ${s.serverIp ?? ""}`
        .toLowerCase()
        .includes(q),
    );
  }, [servers, serverQuery]);

  // 结构判定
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

    if (nodes.length === 0) problems.push("先把服务器拖进画布");
    if (entries.length !== 1) problems.push("有且只有一个入口(无入线的机器)");
    if (exits.length !== 1) problems.push("有且只有一个落地(无出线的机器)");
    // 环检测:BFS 可达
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
        problems.push("有机器不在入口到落地的路径上(含环)");
    }

    return { entries, exits, problems };
  }, [nodes, edges]);

  // 全部路径(枚举入口→落地,用于生成多条并行链)
  const allPaths = useMemo((): number[][] => {
    if (structure.entries.length !== 1 || structure.exits.length !== 1)
      return [];
    const entry = structure.entries[0].id;
    const exit = structure.exits[0].id;
    const adj = new Map<number, number[]>();

    for (const e of edges) {
      const l = adj.get(e.from) ?? [];

      l.push(e.to);
      adj.set(e.from, l);
    }
    const paths: number[][] = [];
    const walk = (cur: number, trail: number[]) => {
      const next = [...trail, cur];

      if (cur === exit) {
        paths.push(next);
        if (paths.length >= 16) return;

        return;
      }
      for (const t of adj.get(cur) ?? []) {
        if (trail.includes(t)) continue; // 防环
        walk(t, next);
        if (paths.length >= 16) return;
      }
    };

    walk(entry, []);

    return paths;
  }, [edges, structure]);

  const addServerToCanvas = (srv: NodeApiItem, x?: number, y?: number) => {
    if (nodes.some((n) => n.id === srv.id)) {
      toast.error("这台机器已经在画布上了");

      return;
    }
    const col = nodes.length;

    setNodes((prev) => [
      ...prev,
      {
        id: srv.id,
        name: srv.name,
        region: srv.region ?? "",
        serverIp: String(srv.serverIp ?? ""),
        port: Number(srv.port ?? 0),
        x: x ?? 140 + (col % 4) * 260,
        y: y ?? 80 + Math.floor(col / 4) * 140,
      },
    ]);
  };

  const svgPoint = (e: React.PointerEvent) => {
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

  const handleSave = async () => {
    if (structure.problems.length > 0) {
      setError(structure.problems.join(";"));

      return;
    }
    if (!name.trim()) {
      setError("请填写隧道名称");

      return;
    }
    const entry = structure.entries[0];
    const exit = structure.exits[0];
    const chainNodes: TunnelChainNodePayload[][] = allPaths.map((path) =>
      // 路径去掉首尾(入口/落地),中段即链上跳
      path.slice(1, -1).map((id) => payloadNode(id)),
    );

    if (chainNodes.length === 0) {
      chainNodes.push([]); // 直连:入口→落地
    }
    const payload = {
      id: initial?.id,
      name: name.trim(),
      forwardMode: "agent" as const,
      transport: transport as "tcp" | "kcp" | "adaptive",
      shape,
      inNodeId: [payloadNode(entry.id)],
      outNodeId: [payloadNode(exit.id)],
      chainNodes,
    };

    setSaving(true);
    setError("");
    try {
      const res = initial?.id
        ? await updateTunnel(payload)
        : await createTunnel(payload);

      if (res.code !== 0) {
        throw new Error(res.msg || "保存失败");
      }
      const created = res.data as { id?: number } | undefined;
      const tunnelID = created?.id ?? initial?.id ?? 0;

      if (tunnelID > 0) {
        await attachHopProbes(tunnelID, edges, nodes);
      }
      toast.success(initial?.id ? "更新成功" : "创建成功");
      onSaved();
    } catch (e) {
      setError(e instanceof Error ? e.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  // 拖放
  const onDrop = (e: React.DragEvent) => {
    e.preventDefault();
    const id = Number(e.dataTransfer.getData("text/plain"));
    const srv = servers.find((s) => s.id === id);

    if (!srv) return;
    const p = svgPoint(e as unknown as React.PointerEvent);

    addServerToCanvas(srv, p.x, p.y);
  };

  const drawNode = (n: CanvasNode) => {
    const isEntry = structure.entries.some((v) => v.id === n.id);
    const isExit = structure.exits.some((v) => v.id === n.id);

    return (
      <g
        key={n.id}
        className="cursor-grab"
        transform={`translate(${n.x}, ${n.y})`}
        onPointerDown={(e) => {
          const start = svgPoint(e);
          const origin = { x: n.x, y: n.y };
          const move = (ev: PointerEvent) => {
            const p = {
              x:
                ev.clientX -
                (svgRef.current?.getBoundingClientRect().left ?? 0),
              y:
                ev.clientY - (svgRef.current?.getBoundingClientRect().top ?? 0),
            };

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
          y={-10}
        >
          {n.name}
        </text>
        <text
          className="fill-muted-foreground text-[11px]"
          textAnchor="middle"
          y={10}
        >
          {isEntry ? "入口" : isExit ? "落地" : n.region || "中转"}
        </text>
        {/* 出线圆点 */}
        <circle
          cx={NODE_W / 2}
          cy={0}
          fill="#94a3b8"
          r={6}
          onPointerDown={(e) => startEdge(n.id, e)}
        />
        {/* 删除 */}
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
    <div className="flex h-[calc(100vh-220px)] flex-col gap-3">
      {/* 工具栏 */}
      <div className="flex flex-wrap items-center gap-3">
        <Input
          className="w-56"
          label="隧道名称"
          placeholder="请输入隧道名称"
          size="sm"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <Select
          className="w-36"
          label="传输"
          selectedKeys={[transport]}
          size="sm"
          onSelectionChange={(keys) =>
            setTransport(
              String(Array.from(keys)[0] ?? "tcp") as
                | "tcp"
                | "kcp"
                | "adaptive",
            )
          }
        >
          <SelectItem key="tcp">tcp</SelectItem>
          <SelectItem key="kcp">kcp</SelectItem>
          <SelectItem key="adaptive">adaptive</SelectItem>
        </Select>
        <Switch isSelected={shape} size="sm" onValueChange={setShape}>
          流量整形
        </Switch>
        <div className="flex-1" />
        <Button size="sm" variant="bordered" onPress={onCancel}>
          取消
        </Button>
        <Button isDisabled={saving} size="sm" onPress={() => void handleSave()}>
          {initial?.id ? "保存修改" : "创建隧道"}
        </Button>
      </div>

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
                className="mb-1 block w-full cursor-grab rounded-md border border-border px-2 py-1.5 text-left text-sm hover:bg-default-100"
                type="button"
                onClick={() => addServerToCanvas(s)}
                onDragStart={(e) => {
                  e.dataTransfer.setData("text/plain", String(s.id));
                  e.dataTransfer.effectAllowed = "copy";
                }}
              >
                <div className="flex items-center gap-1.5">
                  <span
                    className={`inline-block size-2 rounded-full ${s.status === 1 ? "bg-emerald-500" : "bg-red-500"}`}
                  />
                  <span className="truncate">{s.name}</span>
                </div>
              </button>
            ))}
            {filteredServers.length === 0 && (
              <p className="text-xs text-muted-foreground">没有匹配的服务器</p>
            )}
          </div>
          <p className="text-[11px] text-muted-foreground">
            拖入画布,或点击添加;从机器右缘圆点拉线到下一台
          </p>
        </div>

        {/* 画布 */}
        <div className="min-h-0 flex-1 overflow-auto rounded-lg border border-border">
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
              const target = nodes.find((n) => {
                const x = n.x;
                const y = n.y;

                return (
                  Math.hypot(p.x - x, p.y - y) < 120 && n.id !== drawing.from
                );
              });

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
                const y1 = from.y;
                const bend = Math.max(40, (drawing.x - x1) / 2);

                return (
                  <path
                    d={`M ${x1} ${y1} C ${x1 + bend} ${y1}, ${drawing.x - bend} ${drawing.y}, ${drawing.x} ${drawing.y}`}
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

/** 保存后为每段连线自动生成逐跳探测任务(上游→下游,复用探测通道)。 */
async function attachHopProbes(
  tunnelID: number,
  edges: CanvasEdge[],
  nodes: CanvasNode[],
) {
  try {
    const res = await getTopologyLinks();
    const existing = (res.data ?? []).filter(
      (l) => !l.id.startsWith(`hop-${tunnelID}-`),
    );
    const byID = new Map(nodes.map((n) => [n.id, n]));

    for (const e of edges) {
      const to = byID.get(e.to);

      if (!to || !to.serverIp || to.port <= 0) continue;
      existing.push({
        id: `hop-${tunnelID}-${e.from}-${e.to}`,
        fromNodeId: e.from,
        mode: "tcp",
        host: to.serverIp,
        port: to.port,
      });
    }
    await saveTopologyLinks(
      existing.map((l) => ({
        id: l.id,
        fromNodeId: l.fromNodeId,
        mode: l.mode,
        host: l.host,
        port: l.port,
        interval: l.interval,
      })),
    );
  } catch {
    // 探测任务失败不影响隧道保存
  }
}
