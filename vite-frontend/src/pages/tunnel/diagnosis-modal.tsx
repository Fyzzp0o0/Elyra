import { useEffect, useState } from "react";
import type { Dispatch, MutableRefObject, SetStateAction } from "react";

import { Button } from "@/shadcn-bridge/heroui/button";
import {
  getNodeList,
  getTunnelTelemetry,
  type TunnelTelemetryView,
} from "@/api";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
} from "@/shadcn-bridge/heroui/modal";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import { Alert } from "@/shadcn-bridge/heroui/alert";
import {
  getDiagnosisQualityDisplay,
  type DiagnosisResult,
} from "@/pages/tunnel/diagnosis";
import { Tunnel } from "@/pages/tunnel/types";


export interface TunnelDiagnosisModalProps {
  currentDiagnosisTunnel: Tunnel | null;
  diagnosisAbortRef: MutableRefObject<AbortController | null>;
  diagnosisLoading: boolean;
  diagnosisModalOpen: boolean;
  diagnosisProgress: {
    total: number;
    completed: number;
    success: number;
    failed: number;
    timedOut: boolean;
  };
  diagnosisResult: DiagnosisResult | null;
  handleDiagnose: (tunnel: Tunnel) => Promise<void>;
  setDiagnosisLoading: Dispatch<SetStateAction<boolean>>;
  setDiagnosisModalOpen: Dispatch<SetStateAction<boolean>>;
}

/** Diagnosis results for one tunnel, streamed as they arrive. */
export function TunnelDiagnosisModal({
  currentDiagnosisTunnel,
  diagnosisAbortRef,
  diagnosisLoading,
  diagnosisModalOpen,
  diagnosisProgress,
  diagnosisResult,
  handleDiagnose,
  setDiagnosisLoading,
  setDiagnosisModalOpen,
}: TunnelDiagnosisModalProps) {
  const [telemetry, setTelemetry] = useState<TunnelTelemetryView | null>(null);
  const [nodeNames, setNodeNames] = useState<Map<number, string>>(new Map());

  useEffect(() => {
    if (!diagnosisModalOpen || !currentDiagnosisTunnel?.id) {
      return;
    }
    let cancelled = false;
    void (async () => {
      try {
        const res = await getTunnelTelemetry(currentDiagnosisTunnel.id);
        if (!cancelled && res.code === 0) {
          setTelemetry(res.data ?? null);
        }
      } catch {
        // 遥测为增强展示,失败静默
      }
      try {
        const nodes = await getNodeList();
        if (!cancelled && nodes.code === 0) {
          setNodeNames(
            new Map((nodes.data ?? []).map((n) => [n.id, n.name])),
          );
        }
      } catch {
        // 节点名失败静默
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [diagnosisModalOpen, currentDiagnosisTunnel?.id]);

  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isOpen={diagnosisModalOpen}
      placement="center"
      scrollBehavior="inside"
      size="4xl"
      onOpenChange={(open) => {
        setDiagnosisModalOpen(open);
        if (!open) {
          diagnosisAbortRef.current?.abort();
          diagnosisAbortRef.current = null;
          setDiagnosisLoading(false);
        }
      }}
    >
      <ModalContent>
        {() => (
          <>
            <ModalHeader closable className="flex flex-col gap-0.5">
              <h2 className="text-base font-semibold">隧道诊断结果</h2>
              {currentDiagnosisTunnel && (
                <div className="flex items-center gap-2">
                  <span className="text-small text-default-500">
                    {currentDiagnosisTunnel.name}
                  </span>
                  <span className="text-xs font-normal text-default-400">
                    {currentDiagnosisTunnel.type === 1
                      ? "端口转发"
                      : "隧道转发"}
                  </span>
                </div>
              )}
            </ModalHeader>
            <ModalBody className="bg-transparent">
              <TelemetryPanel
                telemetry={telemetry}
                tunnel={currentDiagnosisTunnel}
                nodeNames={nodeNames}
              />
              {diagnosisResult ? (
                <div className="space-y-4">
                  {diagnosisLoading && (
                    <div className="flex items-center justify-between border-b border-divider pb-3">
                      <div className="flex items-center gap-2 text-sm text-default-600">
                        <Spinner size="sm" />
                        <span>
                          正在诊断 {diagnosisProgress.completed}/
                          {diagnosisProgress.total > 0
                            ? diagnosisProgress.total
                            : "?"}
                        </span>
                      </div>
                      <span className="text-xs font-normal text-default-400">
                        流式更新中
                      </span>
                    </div>
                  )}

                  {diagnosisProgress.timedOut && (
                    <Alert
                      color="warning"
                      description="诊断超时（单条30秒 / 整体2分钟），以下为当前已完成结果。"
                      title="诊断超时"
                      variant="flat"
                    />
                  )}

                  {/* 统计摘要 */}
                  <div className="grid grid-cols-3 divide-x divide-divider border-y border-divider">
                    <div className="py-3 text-center">
                      <div className="text-2xl font-semibold tabular-nums text-foreground">
                        {diagnosisProgress.total > 0
                          ? diagnosisProgress.total
                          : diagnosisResult.results.length}
                      </div>
                      <div className="text-xs text-default-500 mt-1">
                        总测试数
                      </div>
                    </div>
                    <div className="py-3 text-center">
                      <div className="text-2xl font-semibold tabular-nums text-success">
                        {diagnosisProgress.completed > 0 ||
                        diagnosisProgress.total > 0
                          ? diagnosisProgress.success
                          : diagnosisResult.results.filter((r) => r.success)
                              .length}
                      </div>
                      <div className="text-xs text-default-500 mt-1">成功</div>
                    </div>
                    <div className="py-3 text-center">
                      <div className="text-2xl font-semibold tabular-nums text-danger">
                        {diagnosisProgress.completed > 0 ||
                        diagnosisProgress.total > 0
                          ? diagnosisProgress.failed
                          : diagnosisResult.results.filter((r) => !r.success)
                              .length}
                      </div>
                      <div className="text-xs text-default-500 mt-1">失败</div>
                    </div>
                  </div>

                  {/* 桌面端表格展示 */}
                  <div className="hidden md:block space-y-3">
                    {(() => {
                      // 使用后端返回的 chainType 和 inx 字段进行分组
                      const groupedResults = {
                        entry: diagnosisResult.results.filter(
                          (r) => r.fromChainType === 1,
                        ),
                        chains: {} as Record<
                          number,
                          typeof diagnosisResult.results
                        >,
                        exit: diagnosisResult.results.filter(
                          (r) => r.fromChainType === 3,
                        ),
                      };

                      // 按 inx 分组链路测试
                      diagnosisResult.results.forEach((r) => {
                        if (r.fromChainType === 2 && r.fromInx != null) {
                          if (!groupedResults.chains[r.fromInx]) {
                            groupedResults.chains[r.fromInx] = [];
                          }
                          groupedResults.chains[r.fromInx].push(r);
                        }
                      });

                      const renderTableSection = (
                        title: string,
                        results: typeof diagnosisResult.results,
                      ) => {
                        if (results.length === 0) return null;

                        return (
                          <div key={title}>
                            <div className="pb-1.5">
                              <h3 className="text-sm font-semibold text-foreground">
                                {title}
                              </h3>
                            </div>
                            <table className="w-full text-sm">
                              <thead className="border-b border-divider text-default-500">
                                <tr>
                                  <th className="py-2 pr-3 text-left font-normal text-xs">
                                    路径
                                  </th>
                                  <th className="px-3 py-2 text-center font-normal text-xs w-20">
                                    状态
                                  </th>
                                  <th className="px-3 py-2 text-center font-normal text-xs w-24">
                                    延迟(ms)
                                  </th>
                                  <th className="px-3 py-2 text-center font-normal text-xs w-24">
                                    丢包率
                                  </th>
                                  <th className="px-3 py-2 text-center font-normal text-xs w-20">
                                    质量
                                  </th>
                                </tr>
                              </thead>
                              <tbody className="divide-y divide-divider">
                                {results.map((result, index) => {
                                  const isDiagnosing = Boolean(
                                    result.diagnosing,
                                  );
                                  const isSuccess = result.success === true;
                                  const quality = getDiagnosisQualityDisplay(
                                    result.averageTime,
                                    result.packetLoss,
                                  );

                                  return (
                                    <tr
                                      key={index}
                                      className="hover:bg-default-50"
                                    >
                                      <td className="py-2 pr-3">
                                        <div className="flex items-center gap-2">
                                          {isDiagnosing ? (
                                            <Spinner size="sm" />
                                          ) : (
                                            <span
                                              className={`w-5 h-5 flex items-center justify-center text-sm ${
                                                isSuccess
                                                  ? "text-success"
                                                  : "text-danger"
                                              }`}
                                            >
                                              {isSuccess ? "✓" : "✗"}
                                            </span>
                                          )}
                                          <div className="flex-1 min-w-0">
                                            <div className="font-medium text-foreground truncate">
                                              {result.description}
                                            </div>
                                            <div className="text-xs text-default-500 truncate">
                                              {result.targetIp}:
                                              {result.targetPort}
                                            </div>
                                            {!isSuccess && !isDiagnosing && (
                                              <div className="mt-0.5 text-xs text-danger break-all">
                                                {result.message || "连接失败"}
                                              </div>
                                            )}
                                          </div>
                                        </div>
                                      </td>
                                      <td className="px-3 py-2 text-center">
                                        <span
                                          className={`text-xs ${isDiagnosing ? "text-default-400" : isSuccess ? "text-default-600" : "text-danger"}`}
                                        >
                                          {isDiagnosing
                                            ? "诊断中"
                                            : isSuccess
                                              ? "成功"
                                              : "失败"}
                                        </span>
                                      </td>
                                      <td className="px-3 py-2 text-center">
                                        {isSuccess ? (
                                          <span className="tabular-nums text-foreground">
                                            {result.averageTime?.toFixed(0)}
                                          </span>
                                        ) : (
                                          <span className="text-default-400">
                                            -
                                          </span>
                                        )}
                                      </td>
                                      <td className="px-3 py-2 text-center">
                                        {isSuccess ? (
                                          <span
                                            className={`tabular-nums ${(result.packetLoss || 0) > 0 ? "text-warning" : "text-foreground"}`}
                                          >
                                            {result.packetLoss?.toFixed(1)}%
                                          </span>
                                        ) : (
                                          <span className="text-default-400">
                                            -
                                          </span>
                                        )}
                                      </td>
                                      <td className="px-3 py-2 text-center">
                                        {isSuccess && quality ? (
                                          <span
                                            className={`whitespace-nowrap text-xs ${quality.color === "warning" ? "text-warning" : quality.color === "danger" ? "text-danger" : "text-default-600"}`}
                                          >
                                            {quality.text}
                                          </span>
                                        ) : (
                                          <span className="text-default-400">
                                            -
                                          </span>
                                        )}
                                      </td>
                                    </tr>
                                  );
                                })}
                              </tbody>
                            </table>
                          </div>
                        );
                      };

                      return (
                        <>
                          {/* 入口测试 */}
                          {renderTableSection("入口测试", groupedResults.entry)}

                          {/* 链路测试（按跳数排序） */}
                          {Object.keys(groupedResults.chains)
                            .map(Number)
                            .sort((a, b) => a - b)
                            .map((hop) =>
                              renderTableSection(
                                `转发链 · 第 ${hop} 跳`,
                                groupedResults.chains[hop],
                              ),
                            )}

                          {/* 出口测试 */}
                          {renderTableSection("出口测试", groupedResults.exit)}
                        </>
                      );
                    })()}
                  </div>

                  {/* 移动端卡片展示 */}
                  <div className="md:hidden space-y-3">
                    {(() => {
                      // 使用后端返回的 chainType 和 inx 字段进行分组
                      const groupedResults = {
                        entry: diagnosisResult.results.filter(
                          (r) => r.fromChainType === 1,
                        ),
                        chains: {} as Record<
                          number,
                          typeof diagnosisResult.results
                        >,
                        exit: diagnosisResult.results.filter(
                          (r) => r.fromChainType === 3,
                        ),
                      };

                      // 按 inx 分组链路测试
                      diagnosisResult.results.forEach((r) => {
                        if (r.fromChainType === 2 && r.fromInx != null) {
                          if (!groupedResults.chains[r.fromInx]) {
                            groupedResults.chains[r.fromInx] = [];
                          }
                          groupedResults.chains[r.fromInx].push(r);
                        }
                      });

                      const renderCardSection = (
                        title: string,
                        results: typeof diagnosisResult.results,
                      ) => {
                        if (results.length === 0) return null;

                        return (
                          <div key={title} className="space-y-2">
                            <div className="border-b border-divider pb-1.5">
                              <h3 className="text-sm font-semibold text-foreground">
                                {title}
                              </h3>
                            </div>
                            {results.map((result, index) => {
                              const isDiagnosing = Boolean(result.diagnosing);
                              const isSuccess = result.success === true;
                              const quality = getDiagnosisQualityDisplay(
                                result.averageTime,
                                result.packetLoss,
                              );

                              return (
                                <div
                                  key={index}
                                  className="border-b border-divider py-3 last:border-b-0"
                                >
                                  <div className="flex items-start gap-2">
                                    <span className="flex h-5 w-4 shrink-0 items-center justify-center">
                                      {isDiagnosing ? (
                                        <Spinner size="sm" />
                                      ) : (
                                        <span
                                          className={`text-sm ${isSuccess ? "text-success" : "text-danger"}`}
                                        >
                                          {isSuccess ? "✓" : "✗"}
                                        </span>
                                      )}
                                    </span>
                                    <div className="min-w-0 flex-1">
                                      <div className="break-words text-sm text-foreground">
                                        {result.description}
                                      </div>
                                      <div className="mt-0.5 break-all text-xs text-default-400">
                                        {result.targetIp}:{result.targetPort}
                                      </div>
                                      <div
                                        className={`mt-1 text-xs tabular-nums ${
                                          isSuccess
                                            ? "text-default-600"
                                            : isDiagnosing
                                              ? "text-default-400"
                                              : "text-danger"
                                        }`}
                                      >
                                        {isSuccess
                                          ? [
                                              `${result.averageTime?.toFixed(0)} ms`,
                                              `丢包 ${result.packetLoss?.toFixed(1)}%`,
                                              quality?.text,
                                            ]
                                              .filter(Boolean)
                                              .join(" · ")
                                          : isDiagnosing
                                            ? result.message || "诊断中…"
                                            : result.message || "连接失败"}
                                      </div>
                                    </div>
                                  </div>
                                </div>
                              );
                            })}
                          </div>
                        );
                      };

                      return (
                        <>
                          {/* 入口测试 */}
                          {renderCardSection("入口测试", groupedResults.entry)}

                          {/* 链路测试（按跳数排序） */}
                          {Object.keys(groupedResults.chains)
                            .map(Number)
                            .sort((a, b) => a - b)
                            .map((hop) =>
                              renderCardSection(
                                `转发链 · 第 ${hop} 跳`,
                                groupedResults.chains[hop],
                              ),
                            )}

                          {/* 出口测试 */}
                          {renderCardSection("出口测试", groupedResults.exit)}
                        </>
                      );
                    })()}
                  </div>
                </div>
              ) : (
                <div className="text-center py-16">
                  <div className="w-16 h-16 flex items-center justify-center mx-auto mb-4">
                    <svg
                      aria-hidden="true"
                      className="w-8 h-8 text-default-400"
                      fill="none"
                      stroke="currentColor"
                      viewBox="0 0 24 24"
                    >
                      <path
                        d="M9.75 9.75l4.5 4.5m0-4.5l-4.5 4.5M21 12a9 9 0 11-18 0 9 9 0 0118 0z"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        strokeWidth={1.5}
                      />
                    </svg>
                  </div>
                  <h3 className="text-sm font-semibold text-foreground">
                    暂无诊断数据
                  </h3>
                </div>
              )}

            </ModalBody>
            <ModalFooter className="border-t border-divider">
              {currentDiagnosisTunnel && (
                <Button
                  color="primary"
                  isLoading={diagnosisLoading}
                  onPress={() => handleDiagnose(currentDiagnosisTunnel)}
                >
                  重新诊断
                </Button>
              )}
            </ModalFooter>
          </>
        )}
      </ModalContent>
    </Modal>
  );
}


// TelemetryPanel — 全链路拓扑状态(实时):数据面遥测驱动的
// 拓扑视图(替代原探测驱动的「隧道质量」):节点 + 跳间实时 RTT +
// 每台机器的连接数与流量,同跳多台上下堆叠。
function TelemetryPanel({
  telemetry,
  tunnel,
  nodeNames,
}: {
  telemetry: TunnelTelemetryView | null;
  tunnel: Tunnel | null;
  nodeNames: Map<number, string>;
}) {
  const [showRaw, setShowRaw] = useState(false);

  if (!telemetry || !tunnel) {
    return null;
  }
  const nameOf = (nodeId: number, fallback: string) =>
    nodeNames.get(nodeId) ?? fallback;

  const entryIds = (tunnel.inNodeId ?? []).map((n) => n.nodeId);
  const hopLevels = tunnel.chainNodes ?? [];
  const exitIds = (tunnel.outNodeId ?? []).map((n) => n.nodeId);
  const hopByKey = new Map(
    telemetry.hops.map((h) => [`${h.hop}:${h.nodeId}`, h]),
  );
  const windows = telemetry.windows ?? [];
  const items = telemetry.items ?? [];

  // 一台机器的状态:活跃(绿,含 RTT)/ 告警(黄)/ 静默(灰)
  const machine = (hopIdx: number, nodeId: number) => {
    const s = hopByKey.get(`${hopIdx}:${nodeId}`);
    if (!s || s.latestMs === 0) {
      return { dot: "bg-default-400", rtt: 0, conns: 0, stale: true };
    }
    if (windows.length > 0) {
      return { dot: "bg-warning", rtt: s.rttMs, conns: s.conns, stale: false };
    }
    return { dot: "bg-success", rtt: s.rttMs, conns: s.conns, stale: false };
  };

  const chip = (name: string, dot: string, sub: string, title: string) => (
    <span
      className="rounded-lg border border-divider bg-background px-2.5 py-1 text-xs"
      title={title}
    >
      <span className={`mr-1.5 inline-block h-2 w-2 rounded-full ${dot}`} />
      <span className="font-medium">{name}</span>
      {sub ? (
        <span className="ml-1.5 text-[10px] text-default-500">{sub}</span>
      ) : null}
    </span>
  );

  // 跳间连线 + RTT 标签(与旧「全链路拓扑状态」同语言)
  const hopLink = (hopIdx: number, nodeId: number) => {
    const m = machine(hopIdx, nodeId);
    const rttColor = m.stale
      ? "text-default-400"
      : m.dot === "bg-warning"
        ? "text-warning"
        : "text-success";
    return (
      <div className="flex min-w-[64px] shrink-0 flex-col items-center px-1">
        <span className={`text-[10px] font-mono leading-none ${rttColor}`}>
          {m.stale ? "—" : m.rtt > 0 ? `${m.rtt}ms` : "在线"}
        </span>
        <div className="relative h-[2px] w-full bg-default-200">
          <span className="absolute -right-1 -top-[3px] h-2 w-2 rounded-full bg-default-400" />
        </div>
      </div>
    );
  };

  return (
    <div className="mb-4 rounded-xl border border-divider bg-content1/40 p-3">
      <h3 className="mb-2 flex items-center gap-1.5 text-sm font-semibold">
        全链路拓扑状态 (实时)
        <span className="text-[10px] font-normal text-default-400">
          数据面自报 · 每 10 秒
        </span>
      </h3>

      {/* 拓扑主行:入口 → 各级中继(上下堆叠)→ 出口 */}
      <div className="flex min-w-max items-center gap-1 overflow-x-auto pb-1">
        {entryIds.map((id) => (
          <span key={`e${id}`} className="flex items-center gap-1">
            {chip(nameOf(id, `入口 #${id}`), "bg-blue-500", "", "入口")}
            <span className="h-px w-4 bg-divider" />
          </span>
        ))}
        {hopLevels.map((level, idx) => (
          <span key={`h${idx}`} className="flex items-center gap-1">
            {hopLink(idx, level[0]?.nodeId ?? 0)}
            <span className="flex flex-col gap-1.5">
              {level.map((n) => {
                const m = machine(idx, n.nodeId);
                return chip(
                  nameOf(n.nodeId, `中继 ${idx + 1}`),
                  m.dot,
                  m.conns > 0 ? `${m.conns}条` : "",
                  m.stale
                    ? "60 秒内无状态"
                    : `${m.conns} 条连接 · RTT ${m.rtt}ms`,
                );
              })}
            </span>
          </span>
        ))}
        {exitIds.length > 0 && (
          <span className="flex items-center gap-1">
            <span className="h-px w-4 bg-divider" />
            <span className="flex flex-col gap-1.5">
              {exitIds.map((id) =>
                chip(nameOf(id, `出口 #${id}`), "bg-default-500", "", "出口"),
              )}
            </span>
          </span>
        )}
      </div>

      {/* 掉包窗口告警 */}
      {windows.length > 0 && (
        <div className="mt-2 flex items-center gap-2 rounded-lg border border-warning/40 bg-warning/10 px-2.5 py-1.5 text-xs text-warning">
          <span>⚠</span>
          <span>{windows[0].msg}</span>
        </div>
      )}

      {/* 每台机器流量明细 */}
      {telemetry.hops.length > 0 && (
        <div className="mt-2 space-y-1">
          {telemetry.hops.map((s) => (
            <div
              key={`${s.hop}-${s.nodeId}`}
              className="flex items-center justify-between rounded-lg border border-divider bg-background px-2.5 py-1 text-xs"
            >
              <span className="flex items-center gap-2">
                <span className="inline-block h-2 w-2 rounded-full bg-success" />
                <span>{nameOf(s.nodeId, `中继 ${s.hop + 1}`)}</span>
                <span className="rounded bg-primary/10 px-1.5 py-0.5 text-primary">
                  {s.conns} 条连接
                </span>
              </span>
              <span className="text-default-500">
                流量 ↑{fmtBytes(s.sent)} ↓{fmtBytes(s.recv)}
                {s.rttMs > 0 ? ` · RTT ${s.rttMs}ms` : ""} · {fmtAgo(s.latestMs)}
              </span>
            </div>
          ))}
        </div>
      )}

      {/* 原始明细 */}
      {items.length > 0 && (
        <button
          className="mt-2 text-xs text-primary"
          type="button"
          onClick={() => setShowRaw((v) => !v)}
        >
          {showRaw ? "▾" : "▸"} 原始明细({items.length} 条)
        </button>
      )}
      {showRaw && (
        <ul className="mt-2 max-h-40 space-y-1 overflow-y-auto">
          {items.map((item, idx) => (
            <li
              key={idx}
              className="flex items-start gap-2 text-xs text-default-600"
            >
              <span className="break-all">{item.msg}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function fmtBytes(n: number): string {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)}G`;
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)}M`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(0)}K`;
  return `${n}B`;
}

function fmtAgo(ms: number): string {
  const d = Date.now() - ms;
  if (d < 60_000) return `${Math.max(1, Math.round(d / 1000))} 秒前`;
  return `${Math.round(d / 60_000)} 分钟前`;
}
