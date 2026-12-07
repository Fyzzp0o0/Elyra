import type { TunnelApiItem } from "@/api/types";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import toast from "react-hot-toast";
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

import { Alert } from "@/shadcn-bridge/heroui/alert";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Card } from "@/shadcn-bridge/heroui/card";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Modal } from "@/shadcn-bridge/heroui/modal";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import { Switch } from "@/shadcn-bridge/heroui/switch";
import {
  getTopologyLinkHistory,
  getTopologyLinks,
  getTopologyOverview,
  getTunnelList,
  saveTopologyLinks,
  type TopologyLink,
  type TopologyLinkHistoryItem,
  type TopologyLinkStats,
  type TopologyOverviewEdge,
  type TopologyOverviewNode,
} from "@/api";
import { TunnelCanvas } from "@/pages/tunnel/tunnel-canvas";
import { LinesView } from "@/pages/relay-lines";
import {
  layoutTopology,
  NODE_HEIGHT,
  NODE_WIDTH,
} from "@/utils/topology-layout";

type NodeHealth = "ok" | "loss" | "offline" | "unknown";

function healthOf(node: TopologyOverviewNode): NodeHealth {
  if (node.status === 0) return "offline";
  if (node.latencyOk) return node.lossPct && node.lossPct > 0 ? "loss" : "ok";

  return "unknown";
}

const HEALTH_FILL: Record<NodeHealth, string> = {
  ok: "fill-emerald-500",
  loss: "fill-amber-500",
  offline: "fill-red-500",
  unknown: "fill-slate-400",
};

const HEALTH_TEXT: Record<NodeHealth, string> = {
  ok: "健康",
  loss: "有丢包",
  offline: "离线",
  unknown: "无数据",
};

const LINK_COLOR = (link: TopologyLink): string => {
  switch (link.status) {
    case "ok":
      return "#10b981";
    case "warn":
      return "#f59e0b";
    case "bad":
      return "#ef4444";
    case "learning":
      return "#3b82f6";
    default:
      break;
  }
  if (!link.latest) return "#94a3b8";
  if (link.latest.ok)
    return link.latest.lossPct && link.latest.lossPct > 0
      ? "#f59e0b"
      : "#10b981";

  return "#ef4444";
};

const STATUS_TEXT: Record<string, string> = {
  ok: "正常",
  warn: "警告",
  bad: "异常",
  learning: "自学习中",
  waiting: "等待结果",
};

const STATUS_CLASS: Record<string, string> = {
  ok: "bg-emerald-500",
  warn: "bg-amber-500",
  bad: "bg-red-500",
  learning: "bg-blue-500",
  waiting: "bg-slate-400",
};

interface Draft {
  fromNodeId: number;
  x: number;
  y: number;
  curX: number;
  curY: number;
}

interface LinkModalState {
  link: TopologyLink | null;
  fromNodeId: number;
}

interface LinkDetailState {
  link: TopologyLink;
  history: TopologyLinkHistoryItem[];
  stats: TopologyLinkStats;
}

const LINK_TARGET_OFFSET = 240;

export default function TopologyPage({
  embedded = false,
}: {
  embedded?: boolean;
}) {
  const [nodes, setNodes] = useState<TopologyOverviewNode[]>([]);
  const [edges, setEdges] = useState<TopologyOverviewEdge[]>([]);
  const [links, setLinks] = useState<TopologyLink[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [editMode, setEditMode] = useState(false);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [modal, setModal] = useState<LinkModalState | null>(null);
  const [detail, setDetail] = useState<LinkDetailState | null>(null);
  const [tunnels, setTunnels] = useState<TunnelApiItem[]>([]);
  const [editor, setEditor] = useState<{ tunnel: TunnelApiItem | null } | null>(
    null,
  );
  const [viewMode, setViewMode] = useState<"topo" | "lines">("topo");
  const svgRef = useRef<SVGSVGElement | null>(null);

  const openDetail = useCallback(async (link: TopologyLink) => {
    try {
      const res = await getTopologyLinkHistory(link.id);

      setDetail({
        link: res.data?.link ?? link,
        history: res.data?.history ?? [],
        stats: res.data?.stats ?? { avg60Ms: 0, failRate: 0, lossRate: 0 },
      });
    } catch {
      setDetail({
        link,
        history: [],
        stats: { avg60Ms: 0, failRate: 0, lossRate: 0 },
      });
    }
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [overview, linksRes, tunnelsRes] = await Promise.all([
        getTopologyOverview(),
        getTopologyLinks(),
        getTunnelList(),
      ]);

      setNodes(overview.data?.nodes ?? []);
      setEdges(overview.data?.edges ?? []);
      setLinks(linksRes.data ?? []);
      setTunnels(tunnelsRes.data ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : "加载拓扑失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  // 探测结果 10 秒轮询(与 agent 上报节奏一致)
  useEffect(() => {
    const timer = setInterval(async () => {
      try {
        const res = await getTopologyLinks();

        setLinks(res.data ?? []);
      } catch {
        // 轮询失败静默,下次重试
      }
    }, 10_000);

    return () => clearInterval(timer);
  }, []);

  const layout = layoutTopology(nodes, edges);
  const nodeByID = new Map(layout.nodes.map((n) => [n.id, n]));

  const svgPoint = (e: React.PointerEvent): { x: number; y: number } => {
    const rect = svgRef.current?.getBoundingClientRect();

    if (!rect) return { x: 0, y: 0 };
    const scaleX = layout.width / rect.width;
    const scaleY = layout.height / rect.height;

    return {
      x: (e.clientX - rect.left) * scaleX,
      y: (e.clientY - rect.top) * scaleY,
    };
  };

  const onCanvasPointerMove = (e: React.PointerEvent) => {
    if (!draft) return;
    const p = svgPoint(e);

    setDraft({ ...draft, curX: p.x, curY: p.y });
  };

  const onCanvasPointerUp = () => {
    if (!draft) return;
    const moved = Math.hypot(draft.curX - draft.x, draft.curY - draft.y) > 24;
    const fromNodeId = draft.fromNodeId;

    setDraft(null);
    if (moved) setModal({ link: null, fromNodeId });
  };

  const persistLinks = async (next: TopologyLink[]) => {
    const res = await saveTopologyLinks(
      next.map((l) => ({
        id: l.id,
        fromNodeId: l.fromNodeId,
        mode: l.mode,
        host: l.host,
        port: l.port,
        interval: l.interval,
      })),
    );

    // 信封非 0 即失败:不得用乐观列表覆盖,否则 10 秒后轮询会用
    // 服务端真实列表把它抹掉,表现为「保存了却消失」。
    if (res.code !== 0 || !res.data) {
      throw new Error(res.msg || "保存探测链路失败");
    }

    setLinks(res.data);
    setModal(null);
  };

  const userNodeX = 40;
  const userNodeY = layout.height / 2;

  return (
    <div
      className={
        embedded
          ? "flex flex-col gap-4"
          : "mx-auto flex max-w-[1400px] flex-col gap-4 p-4 md:p-6"
      }
    >
      {!embedded && (
        <div className="flex items-center justify-between">
          <div>
            <h1 className="text-xl font-semibold">链路拓扑</h1>
            <p className="mt-1 text-sm text-muted-foreground">
              用户 → 入口 → 中转 → 落地
              的链路全景;开启「拖拽编辑」后从节点右缘拉线即可新增探测
            </p>
          </div>
          <div className="flex items-center gap-3">
            <Button
              color="primary"
              size="sm"
              onPress={() => setEditor({ tunnel: null })}
            >
              新建隧道
            </Button>
            <Switch isSelected={editMode} onValueChange={setEditMode}>
              拖拽编辑
            </Switch>
            <Button size="sm" variant="bordered" onPress={() => void load()}>
              刷新
            </Button>
          </div>
        </div>
      )}
      {embedded && (
        <div className="flex flex-wrap items-center gap-3">
          <Button
            color="primary"
            size="sm"
            onPress={() => setEditor({ tunnel: null })}
          >
            新建隧道
          </Button>
          <div className="flex gap-1 rounded-md border border-border p-0.5">
            {(
              [
                ["topo", "拓扑"],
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
          {viewMode === "topo" && (
            <Switch isSelected={editMode} onValueChange={setEditMode}>
              拖拽编辑
            </Switch>
          )}
          <Button size="sm" variant="bordered" onPress={() => void load()}>
            刷新
          </Button>
          {viewMode === "topo" && (
            <span className="text-xs text-muted-foreground">
              拖拽编辑下点击某条隧道链可进画布修改
            </span>
          )}
        </div>
      )}

      <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
        {(["ok", "loss", "offline", "unknown"] as NodeHealth[]).map((h) => (
          <span key={h} className="inline-flex items-center gap-1.5">
            <span
              className={`inline-block size-2.5 rounded-full ${HEALTH_FILL[h]}`}
            />
            {HEALTH_TEXT[h]}
          </span>
        ))}
        <span className="inline-flex items-center gap-1.5">
          <span className="inline-block size-2.5 rounded-full bg-pink-300" />
          探测链路
        </span>
      </div>

      {viewMode === "lines" ? (
        <LinesView />
      ) : error ? (
        <Alert color="danger">{error}</Alert>
      ) : (
        <Card className="overflow-hidden">
          {loading && nodes.length === 0 ? (
            <div className="flex h-64 items-center justify-center">
              <Spinner label="加载中…" />
            </div>
          ) : nodes.length === 0 ? (
            <div className="flex h-64 items-center justify-center text-sm text-muted-foreground">
              还没有节点与隧道,先在「服务器」与「隧道」页建立链路
            </div>
          ) : (
            <div className="max-h-[calc(100vh-240px)] overflow-auto">
              <svg
                ref={svgRef}
                aria-label="链路拓扑画布"
                className="block touch-none select-none"
                height={layout.height}
                role="img"
                viewBox={`0 0 ${layout.width} ${layout.height}`}
                width={layout.width}
                onPointerLeave={onCanvasPointerUp}
                onPointerMove={onCanvasPointerMove}
                onPointerUp={onCanvasPointerUp}
              >
                {layout.edges.map((e, i) => {
                  const hopLinks = links.filter(
                    (l) => l.id.startsWith(`hop-${e.tunnelId}-`) && l.latest,
                  );
                  const hopColor = (() => {
                    if (hopLinks.length === 0) return null;
                    const statuses = hopLinks.map(
                      (h) => h.status ?? (h.latest?.ok ? "ok" : "bad"),
                    );

                    if (statuses.includes("bad")) return "#ef4444";
                    if (statuses.includes("warn")) return "#f59e0b";
                    if (statuses.includes("learning")) return "#3b82f6";

                    return "#10b981";
                  })();
                  const hopAvg = (() => {
                    const lats = hopLinks
                      .map((h) => h.latest?.latencyMs)
                      .filter((v): v is number => typeof v === "number");

                    if (lats.length === 0) return null;

                    return lats.reduce((a, b) => a + b, 0) / lats.length;
                  })();

                  return (
                    <g
                      key={`${e.source}-${e.target}-${e.tunnelId}-${i}`}
                      className={
                        editMode && e.tunnelId > 0
                          ? "cursor-pointer"
                          : undefined
                      }
                      onClick={() => {
                        if (editMode && e.tunnelId > 0) {
                          const t = tunnels.find((x) => x.id === e.tunnelId);

                          if (t) setEditor({ tunnel: t });
                        }
                      }}
                    >
                      <path
                        d={e.path}
                        fill="none"
                        opacity={0.7}
                        stroke={
                          e.source === 0 ? "#f472b6" : (hopColor ?? "#94a3b8")
                        }
                        strokeDasharray={e.source === 0 ? "6 4" : undefined}
                        strokeWidth={hopColor ? 2 : 1.5}
                      />
                      <text
                        className="fill-slate-400 text-[10px]"
                        textAnchor="middle"
                        x={(e.x1 + e.x2) / 2}
                        y={(e.y1 + e.y2) / 2 - 4}
                      >
                        {e.tunnelName}
                        {hopAvg !== null ? ` · ${Math.round(hopAvg)}ms` : ""}
                      </text>
                    </g>
                  );
                })}

                {/* 探测链路(逐跳 hop-* 已画在隧道链边上,不再单独成药丸) */}
                {links
                  .filter((l) => !l.id.startsWith("hop-"))
                  .map((link, i) => {
                    const from = nodeByID.get(link.fromNodeId);

                    if (!from) return null;
                    const tx = from.x + NODE_WIDTH / 2 + LINK_TARGET_OFFSET;
                    const ty = from.y - 30 + (i % 3) * 26;
                    const x1 = from.x + NODE_WIDTH / 2;
                    const bend = Math.max(48, (tx - x1) / 2);
                    const path = `M ${x1} ${from.y} C ${x1 + bend} ${from.y}, ${tx - bend} ${ty}, ${tx} ${ty}`;

                    return (
                      <g
                        key={link.id}
                        className="cursor-pointer"
                        onClick={() => {
                          if (editMode) {
                            setModal({ link, fromNodeId: link.fromNodeId });

                            return;
                          }
                          void openDetail(link);
                        }}
                      >
                        <path
                          d={path}
                          fill="none"
                          stroke={LINK_COLOR(link)}
                          strokeDasharray="4 3"
                          strokeWidth={2}
                        />
                        <rect
                          className="fill-card stroke-border"
                          height={28}
                          rx={8}
                          width={104}
                          x={tx - 52}
                          y={ty - 14}
                        />
                        <text
                          className="fill-foreground text-[10px]"
                          textAnchor="middle"
                          x={tx}
                          y={ty - 2}
                        >
                          {link.host}
                          {link.port > 0 ? `:${link.port}` : ""}
                        </text>
                        <text
                          className="fill-muted-foreground text-[9px]"
                          textAnchor="middle"
                          x={tx}
                          y={ty + 10}
                        >
                          {link.latest
                            ? link.latest.ok
                              ? `${Math.round(link.latest.latencyMs ?? 0)} ms`
                              : "失败"
                            : "等待结果"}
                        </text>
                      </g>
                    );
                  })}

                {/* 拖拽临时线 */}
                {draft && (
                  <path
                    d={`M ${draft.x} ${draft.y} C ${(draft.x + draft.curX) / 2} ${draft.y}, ${(draft.x + draft.curX) / 2} ${draft.curY}, ${draft.curX} ${draft.curY}`}
                    fill="none"
                    stroke="#f472b6"
                    strokeDasharray="4 3"
                    strokeWidth={2}
                  />
                )}

                {/* 用户伪节点 */}
                <g transform={`translate(${userNodeX}, ${userNodeY})`}>
                  <rect
                    className="fill-pink-50 stroke-pink-300"
                    height={NODE_HEIGHT}
                    rx={14}
                    strokeDasharray="6 4"
                    width={NODE_WIDTH}
                    x={-NODE_WIDTH / 2}
                    y={-NODE_HEIGHT / 2}
                  />
                  <text
                    className="fill-pink-600 text-sm font-medium"
                    dy="-6"
                    textAnchor="middle"
                  >
                    用户
                  </text>
                  <text
                    className="fill-pink-400 text-[10px]"
                    dy="14"
                    textAnchor="middle"
                  >
                    入站流量
                  </text>
                </g>

                {layout.nodes.map((node) => {
                  const health = healthOf(node);

                  return (
                    <g
                      key={node.id}
                      transform={`translate(${node.x}, ${node.y})`}
                    >
                      <rect
                        className="fill-card stroke-border"
                        height={NODE_HEIGHT}
                        rx={12}
                        width={NODE_WIDTH}
                        x={-NODE_WIDTH / 2}
                        y={-NODE_HEIGHT / 2}
                      />
                      <circle
                        className={HEALTH_FILL[health]}
                        cx={-NODE_WIDTH / 2 + 22}
                        cy={-NODE_HEIGHT / 2 + 22}
                        r={7}
                      />
                      <text
                        className="fill-foreground text-sm font-medium"
                        x={-NODE_WIDTH / 2 + 38}
                        y={-NODE_HEIGHT / 2 + 26}
                      >
                        {node.name}
                      </text>
                      <text
                        className="fill-muted-foreground text-[11px]"
                        textAnchor="middle"
                        y={NODE_HEIGHT / 2 - 22}
                      >
                        {node.region || node.serverIp || "—"}
                      </text>
                      <text
                        className="fill-muted-foreground text-[11px]"
                        textAnchor="middle"
                        y={NODE_HEIGHT / 2 - 6}
                      >
                        {health === "ok"
                          ? `${node.latencyMs ?? 0} ms`
                          : health === "offline"
                            ? HEALTH_TEXT[health]
                            : `${HEALTH_TEXT[health]}${node.lossPct ? ` ${node.lossPct}%` : ""}`}
                      </text>
                      {editMode && (
                        <circle
                          className="fill-pink-400 stroke-card"
                          cx={NODE_WIDTH / 2 + 10}
                          cy={0}
                          r={7}
                          onPointerDown={(e) => {
                            e.stopPropagation();
                            setDraft({
                              fromNodeId: node.id,
                              x: node.x + NODE_WIDTH / 2,
                              y: node.y,
                              curX: node.x + NODE_WIDTH / 2,
                              curY: node.y,
                            });
                          }}
                        />
                      )}
                    </g>
                  );
                })}
              </svg>
            </div>
          )}
        </Card>
      )}

      <LinkModal
        modal={modal}
        onClose={() => setModal(null)}
        onDelete={(id) => {
          void persistLinks(links.filter((l) => l.id !== id)).catch((e) =>
            toast.error(e instanceof Error ? e.message : "删除失败"),
          );
        }}
        onSave={(link) => {
          const rest = links.filter((l) => l.id !== link.id);

          void persistLinks([...rest, link]).catch((e) =>
            toast.error(e instanceof Error ? e.message : "保存失败"),
          );
        }}
      />
      <LinkDetailModal detail={detail} onClose={() => setDetail(null)} />
      <Modal
        isOpen={editor !== null}
        size="full"
        onOpenChange={(open) => !open && setEditor(null)}
      >
        {editor && (
          <TunnelCanvas
            initial={editor.tunnel}
            onCancel={() => setEditor(null)}
            onSaved={() => {
              setEditor(null);
              void load();
            }}
          />
        )}
      </Modal>
    </div>
  );
}

function LinkModal({
  modal,
  onClose,
  onSave,
  onDelete,
}: {
  modal: LinkModalState | null;
  onClose: () => void;
  onSave: (link: TopologyLink) => void;
  onDelete: (id: string) => void;
}) {
  const [host, setHost] = useState("");
  const [port, setPort] = useState("443");
  const [mode, setMode] = useState("tcp");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (modal) {
      setHost(modal.link?.host ?? "");
      setPort(String(modal.link?.port ?? 443));
      setMode(modal.link?.mode ?? "tcp");
      setBusy(false);
    }
  }, [modal]);

  const fromNodeId = modal?.fromNodeId ?? 0;

  return (
    <Modal
      isOpen={modal !== null}
      size="md"
      onOpenChange={(open) => !open && onClose()}
    >
      <div className="flex flex-col gap-4 p-2">
        <h2 className="text-base font-semibold">
          {modal?.link ? "编辑探测链路" : "新建探测链路"}
        </h2>
        <Input
          label="目标地址(IP 或域名)"
          placeholder="1.2.3.4 或 example.com"
          value={host}
          onChange={(e) => setHost(e.target.value)}
        />
        <div className="flex gap-3">
          <Input
            className="w-28"
            isDisabled={mode === "icmp"}
            label="端口"
            type="number"
            value={port}
            onChange={(e) => setPort(e.target.value)}
          />
          <Select
            className="flex-1"
            label="探测模式"
            selectedKeys={[mode]}
            onSelectionChange={(keys) =>
              setMode(String(Array.from(keys)[0] ?? "tcp"))
            }
          >
            <SelectItem key="tcp">仅 TCP(防禁 Ping)</SelectItem>
            <SelectItem key="both">TCP + ICMP</SelectItem>
            <SelectItem key="icmp">仅 ICMP</SelectItem>
          </Select>
        </div>
        {mode !== "tcp" && (
          <p className="text-xs text-muted-foreground">
            ICMP 探测需要节点以 root 运行(安装脚本默认具备)
          </p>
        )}
        <div className="flex items-center justify-between pt-2">
          {modal?.link ? (
            <Button
              color="danger"
              size="sm"
              variant="light"
              onPress={() => onDelete(modal.link!.id)}
            >
              删除
            </Button>
          ) : (
            <span />
          )}
          <div className="flex gap-2">
            <Button size="sm" variant="bordered" onPress={onClose}>
              取消
            </Button>
            <Button
              isDisabled={
                busy || !host.trim() || (mode !== "icmp" && !Number(port))
              }
              size="sm"
              onPress={async () => {
                setBusy(true);
                onSave({
                  id: modal?.link?.id ?? `L${Date.now()}`,
                  fromNodeId,
                  mode: mode as TopologyLink["mode"],
                  host: host.trim(),
                  port: mode === "icmp" ? 0 : Number(port),
                });
              }}
            >
              保存
            </Button>
          </div>
        </div>
      </div>
    </Modal>
  );
}

function LinkDetailModal({
  detail,
  onClose,
}: {
  detail: LinkDetailState | null;
  onClose: () => void;
}) {
  const [windowMins, setWindowMins] = useState(60);

  const status = detail?.link.status ?? "waiting";
  const cutoff = Date.now() - windowMins * 60_000;
  const data = (detail?.history ?? [])
    .filter((s) => s.at >= cutoff)
    .map((s) => ({
      time: new Date(s.at).toLocaleTimeString("zh-CN", { hour12: false }),
      ms: s.ok ? Math.round(s.latencyMs) : null,
    }));

  // 抖动 = 近 60 秒成功样本延迟的标准差(客户端计算,无需后端)
  const jitterMs = useMemo(() => {
    const since = Date.now() - 60_000;
    const lats = (detail?.history ?? [])
      .filter((s) => s.ok && s.at >= since)
      .map((s) => s.latencyMs);

    if (lats.length < 2) return 0;
    const mean = lats.reduce((a, b) => a + b, 0) / lats.length;
    const variance =
      lats.reduce((a, b) => a + (b - mean) ** 2, 0) / lats.length;

    return Math.sqrt(variance);
  }, [detail]);

  return (
    <Modal
      isOpen={detail !== null}
      size="lg"
      onOpenChange={(open) => !open && onClose()}
    >
      <div className="flex flex-col gap-4 p-2">
        <div className="flex items-center justify-between">
          <h2 className="text-base font-semibold">
            {detail?.link.host}
            {detail?.link.port ? `:${detail.link.port}` : ""} ·{" "}
            {detail?.link.mode}
          </h2>
          <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
            <span
              className={`inline-block size-2.5 rounded-full ${STATUS_CLASS[status] ?? "bg-slate-400"}`}
            />
            {STATUS_TEXT[status] ?? status}
            {detail?.link.baselineMs
              ? ` · 基线 ${Math.round(detail.link.baselineMs)} ms`
              : ""}
          </span>
        </div>

        <div className="grid grid-cols-4 gap-3">
          <StatCard
            label="60 秒均值"
            value={`${Math.round(detail?.stats.avg60Ms ?? 0)} ms`}
          />
          <StatCard label="抖动" value={`${Math.round(jitterMs)} ms`} />
          <StatCard
            label="TCP 失败率"
            value={`${((detail?.stats.failRate ?? 0) * 100).toFixed(1)}%`}
          />
          <StatCard
            label="丢包率"
            value={`${(detail?.stats.lossRate ?? 0).toFixed(1)}%`}
          />
        </div>

        <div className="flex items-center justify-between">
          <span className="text-xs text-muted-foreground">历史延迟曲线</span>
          <div className="flex gap-2">
            {[30, 60].map((m) => (
              <Button
                key={m}
                size="sm"
                variant={windowMins === m ? "solid" : "bordered"}
                onPress={() => setWindowMins(m)}
              >
                {m}m
              </Button>
            ))}
          </div>
        </div>

        <div className="h-48">
          {data.length === 0 ? (
            <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
              该窗口暂无探测数据
            </div>
          ) : (
            <ResponsiveContainer height="100%" width="100%">
              <LineChart
                data={data}
                margin={{ top: 4, right: 8, bottom: 0, left: -12 }}
              >
                <CartesianGrid
                  className="stroke-border"
                  strokeDasharray="3 3"
                />
                <XAxis dataKey="time" tick={{ fontSize: 10 }} />
                <YAxis tick={{ fontSize: 10 }} unit="ms" />
                <Tooltip />
                <Line
                  connectNulls
                  dataKey="ms"
                  dot={false}
                  stroke={LINK_COLOR(detail?.link ?? ({} as TopologyLink))}
                  strokeWidth={1.5}
                  type="monotone"
                />
              </LineChart>
            </ResponsiveContainer>
          )}
        </div>
      </div>
    </Modal>
  );
}

function StatCard({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border border-border p-3">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className="mt-1 text-lg font-semibold">{value}</div>
    </div>
  );
}
