import { useCallback, useEffect, useState } from "react";

import { Alert } from "@/shadcn-bridge/heroui/alert";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Card } from "@/shadcn-bridge/heroui/card";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import {
  getTopologyOverview,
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

export default function TopologyPage() {
  const [nodes, setNodes] = useState<TopologyOverviewNode[]>([]);
  const [edges, setEdges] = useState<TopologyOverviewEdge[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const res = await getTopologyOverview();

      setNodes(res.data?.nodes ?? []);
      setEdges(res.data?.edges ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : "加载拓扑失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const layout = layoutTopology(nodes, edges);
  const userNode = {
    x: 40 + 0 * 260,
    y: layout.height / 2,
  };

  return (
    <div className="mx-auto flex max-w-[1400px] flex-col gap-4 p-4 md:p-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold">链路拓扑</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            用户 → 入口 → 中转 → 落地 的链路全景,节点颜色跟随最新延迟健康状态
          </p>
        </div>
        <Button size="sm" variant="bordered" onPress={() => void load()}>
          刷新
        </Button>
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
                aria-label="链路拓扑画布"
                className="block"
                height={layout.height}
                role="img"
                viewBox={`0 0 ${layout.width} ${layout.height}`}
                width={layout.width}
              >
                {layout.edges.map((e, i) => (
                  <g key={`${e.source}-${e.target}-${e.tunnelId}-${i}`}>
                    <path
                      d={e.path}
                      fill="none"
                      opacity={0.7}
                      stroke={e.source === 0 ? "#f472b6" : "#94a3b8"}
                      strokeDasharray={e.source === 0 ? "6 4" : undefined}
                      strokeWidth={e.source === 0 ? 1.5 : 1.5}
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

                {/* 用户伪节点 */}
                <g transform={`translate(${userNode.x}, ${userNode.y})`}>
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
                    </g>
                  );
                })}
              </svg>
            </div>
          )}
        </Card>
      )}
    </div>
  );
}
