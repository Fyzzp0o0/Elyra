import { useCallback, useEffect, useRef, useState } from "react";

import { Alert } from "@/shadcn-bridge/heroui/alert";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Card } from "@/shadcn-bridge/heroui/card";
import { Input } from "@/shadcn-bridge/heroui/input";
import { Modal } from "@/shadcn-bridge/heroui/modal";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import { Switch } from "@/shadcn-bridge/heroui/switch";
import {
  getTopologyLinks,
  getTopologyOverview,
  saveTopologyLinks,
  type TopologyLink,
  type TopologyOverviewEdge,
  type TopologyOverviewNode,
} from "@/api";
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
  if (!link.latest) return "#94a3b8";
  if (link.latest.ok)
    return link.latest.lossPct && link.latest.lossPct > 0
      ? "#f59e0b"
      : "#10b981";

  return "#ef4444";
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

const LINK_TARGET_OFFSET = 240;

export default function TopologyPage() {
  const [nodes, setNodes] = useState<TopologyOverviewNode[]>([]);
  const [edges, setEdges] = useState<TopologyOverviewEdge[]>([]);
  const [links, setLinks] = useState<TopologyLink[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [editMode, setEditMode] = useState(false);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [modal, setModal] = useState<LinkModalState | null>(null);
  const svgRef = useRef<SVGSVGElement | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [overview, linksRes] = await Promise.all([
        getTopologyOverview(),
        getTopologyLinks(),
      ]);

      setNodes(overview.data?.nodes ?? []);
      setEdges(overview.data?.edges ?? []);
      setLinks(linksRes.data ?? []);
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

    setLinks(res.data ?? next);
    setModal(null);
  };

  const userNodeX = 40;
  const userNodeY = layout.height / 2;

  return (
    <div className="mx-auto flex max-w-[1400px] flex-col gap-4 p-4 md:p-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold">链路拓扑</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            用户 → 入口 → 中转 → 落地
            的链路全景;开启「拖拽编辑」后从节点右缘拉线即可新增探测
          </p>
        </div>
        <div className="flex items-center gap-3">
          <Switch isSelected={editMode} onValueChange={setEditMode}>
            拖拽编辑
          </Switch>
          <Button size="sm" variant="bordered" onPress={() => void load()}>
            刷新
          </Button>
        </div>
      </div>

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

      {error ? (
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
                {layout.edges.map((e, i) => (
                  <g key={`${e.source}-${e.target}-${e.tunnelId}-${i}`}>
                    <path
                      d={e.path}
                      fill="none"
                      opacity={0.7}
                      stroke={e.source === 0 ? "#f472b6" : "#94a3b8"}
                      strokeDasharray={e.source === 0 ? "6 4" : undefined}
                      strokeWidth={1.5}
                    />
                    <text
                      className="fill-slate-400 text-[10px]"
                      textAnchor="middle"
                      x={(e.x1 + e.x2) / 2}
                      y={(e.y1 + e.y2) / 2 - 4}
                    >
                      {e.tunnelName}
                    </text>
                  </g>
                ))}

                {/* 探测链路 */}
                {links.map((link, i) => {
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
                      className={editMode ? "cursor-pointer" : undefined}
                      onClick={
                        editMode
                          ? () =>
                              setModal({ link, fromNodeId: link.fromNodeId })
                          : undefined
                      }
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
          void persistLinks(links.filter((l) => l.id !== id));
        }}
        onSave={(link) => {
          const rest = links.filter((l) => l.id !== link.id);

          void persistLinks([...rest, link]);
        }}
      />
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
            ICMP 探测将在后续版本生效;当前可先保存,agent 会回报占位状态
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
