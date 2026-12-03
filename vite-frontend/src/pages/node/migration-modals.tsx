import { useEffect, useRef, useState } from "react";
import {
  AlertTriangle,
  Copy,
  RotateCcw,
  Server,
  Trash2,
  Undo2,
} from "lucide-react";
import toast from "react-hot-toast";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { Input } from "@/shadcn-bridge/heroui/input";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import {
  cancelNodeMigrate,
  getNodeMigrateCommand,
  listNodeArchives,
  purgeNodeArchive,
  redeployNode,
  restoreNodeArchive,
  updateNode,
  type NodeArchiveItem,
  type NodeRedeployReport,
} from "@/api";
import { useI18n } from "@/i18n";
import { copyWithToast } from "@/utils/clipboard";
import type { Node } from "@/pages/node/types";

const INLINE_CODE =
  "rounded bg-default-100 px-1.5 py-0.5 font-mono text-[11px] dark:bg-default-100/60";

/** 换机迁移向导:命令 → 改地址 → 确认恢复。 */
export function MigrationWizardModal({
  node,
  isOpen,
  onClose,
}: {
  node: Node | null;
  isOpen: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [command, setCommand] = useState("");
  const [newIP, setNewIP] = useState("");
  const [report, setReport] = useState<NodeRedeployReport | null>(null);
  const [checking, setChecking] = useState(false);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    if (isOpen && node) {
      setStep(1);
      setCommand("");
      setReport(null);
      setNewIP("");
      getNodeMigrateCommand(node.id)
        .then((res) => {
          if (res.code === 0) setCommand(res.data.installCommand);
          else toast.error(res.msg || String(res.code));
        })
        .catch((err) => toast.error(String(err)));
    }
    return () => {
      if (timerRef.current !== null) window.clearInterval(timerRef.current);
    };
  }, [isOpen, node]);

  const copyCommand = async () => {
    if (!command) return;
    await copyWithToast(command);
  };

  const saveIP = async () => {
    if (!node || !newIP.trim()) {
      toast.error(t("请输入新机器地址"));
      return;
    }
    try {
      await updateNode({ id: node.id, serverIp: newIP.trim() });
      toast.success(t("地址已更新,订阅与分享链接将自动使用新地址"));
      setStep(3);
    } catch (err) {
      toast.error(String(err));
    }
  };

  const checkRestore = async () => {
    if (!node) return;
    setChecking(true);
    try {
      const res = await redeployNode(node.id);
      if (res.code !== 0) {
        toast.error(res.msg || String(res.code));
        return;
      }
      setReport(res.data);
      if (res.data.offline) {
        toast(t("新机器尚未上线:恢复任务已挂起,上线后自动执行"), {
          icon: "⏳",
        });
      }
    } catch (err) {
      toast.error(String(err));
    } finally {
      setChecking(false);
    }
  };

  const cancelMigrate = async () => {
    if (!node) return;
    try {
      await cancelNodeMigrate(node.id);
      toast.success(t("已取消迁移,迁移命令作废"));
      onClose();
    } catch (err) {
      toast.error(String(err));
    }
  };

  return (
    <Modal
      isOpen={isOpen && Boolean(node)}
      placement="center"
      size="lg"
      scrollBehavior="inside"
      onClose={onClose}
    >
      <ModalContent>
        <ModalHeader closable>
          <div className="flex items-center gap-3">
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-default-100 text-foreground">
              <Server className="h-4 w-4" strokeWidth={1.75} />
            </span>
            <div className="min-w-0">
              <div className="text-base font-semibold leading-tight">
                {t("换机迁移")} · {node?.name}
              </div>
              <div className="mt-0.5 truncate text-xs text-default-500">
                {t("新机器接管同一节点身份,配置自动恢复")}
              </div>
            </div>
          </div>
        </ModalHeader>

        <ModalBody className="space-y-3.5 pt-1">
          {/* 步骤指示 */}
          <div className="flex items-center gap-2 text-xs text-default-500">
            {[1, 2, 3].map((s) => (
              <Chip
                key={s}
                size="sm"
                variant={step >= s ? "solid" : "bordered"}
                color={step >= s ? "primary" : "default"}
              >
                {s}
              </Chip>
            ))}
            <span>
              {step === 1 && t("1. 新机器执行安装命令")}
              {step === 2 && t("2. 更新节点地址")}
              {step === 3 && t("3. 确认配置恢复")}
            </span>
          </div>

          {step === 1 && (
            <>
              <div className="overflow-hidden rounded-xl border border-zinc-800/90 bg-zinc-950 text-zinc-100">
                <div className="flex items-center justify-between gap-2 border-b border-white/10 bg-white/[0.04] px-3.5 py-2">
                  <span className="font-mono text-xs text-emerald-400">$</span>
                  <Button
                    size="sm"
                    variant="light"
                    className="bg-white/10 text-zinc-200 hover:bg-white/15 hover:text-white"
                    onPress={copyCommand}
                  >
                    <Copy className="h-3.5 w-3.5" />
                    {t("复制")}
                  </Button>
                </div>
                <pre className="m-0 max-h-[200px] overflow-auto whitespace-pre-wrap break-all p-3.5 font-mono text-[12.5px] leading-relaxed text-zinc-100">
                  {command || t("正在生成命令…")}
                </pre>
              </div>
              <p className="text-xs leading-relaxed text-default-500">
                {t("在新机器上以 root 执行;旧机器上的业务不会被中断。")}
              </p>
            </>
          )}

          {step === 2 && (
            <>
              <div className="space-y-2">
                <div className="text-xs text-default-500">
                  {t("当前地址")}:{" "}
                  <code className={INLINE_CODE}>{node?.serverIp}</code>
                </div>
                <Input
                  label={t("新机器地址(IP 或域名)")}
                  placeholder="例如 1.2.3.4"
                  value={newIP}
                  onChange={(e) => setNewIP(e.target.value)}
                />
              </div>
              <p className="text-xs leading-relaxed text-default-500">
                {t("地址只影响分享链接/订阅与探测;隧道与转发配置不受影响。")}
              </p>
            </>
          )}

          {step === 3 && (
            <>
              <div className="space-y-2">
                <div className="flex items-center gap-2 text-xs text-default-500">
                  {t("新机器上线后,面板会自动恢复该节点的内核、共享监听与本地转发。")}
                </div>
                {report && (
                  <div className="space-y-1.5 rounded-lg border border-divider/60 bg-default-50/70 p-3 text-xs dark:bg-default-100/20">
                    <div>
                      {t("隧道重推")}:{" "}
                      {report.offline
                        ? t("节点离线,已挂起")
                        : `${t("成功")} ${report.tunnels.ok}${report.tunnels.failed.length ? ` / ${t("失败")} ${report.tunnels.failed.length}` : ""}`}
                    </div>
                    <div>
                      {t("转发恢复")}: {report.forwards ? t("已触发") : report.offline ? t("挂起") : t("失败")}
                    </div>
                    <div>
                      {t("内核恢复")}: {report.kernels ? t("已触发") : report.offline ? t("挂起") : t("失败")}
                    </div>
                  </div>
                )}
              </div>
            </>
          )}
        </ModalBody>

        <ModalFooter className="items-center justify-between gap-2">
          <Button size="sm" variant="light" color="danger" onPress={cancelMigrate}>
            {t("取消迁移")}
          </Button>
          <div className="ml-auto flex items-center gap-2">
            {step === 1 && (
              <Button size="sm" color="primary" onPress={() => setStep(2)}>
                {t("下一步:更新地址")}
              </Button>
            )}
            {step === 2 && (
              <>
                <Button size="sm" variant="light" onPress={() => setStep(1)}>
                  {t("上一步")}
                </Button>
                <Button size="sm" color="primary" onPress={saveIP}>
                  {t("保存并确认恢复")}
                </Button>
              </>
            )}
            {step === 3 && (
              <>
                <Button
                  size="sm"
                  variant="bordered"
                  isDisabled={checking}
                  onPress={checkRestore}
                >
                  {checking ? <Spinner size="sm" /> : <RotateCcw className="h-3.5 w-3.5" />}
                  {t("检查恢复状态")}
                </Button>
                <Button size="sm" color="primary" onPress={onClose}>
                  {t("完成")}
                </Button>
              </>
            )}
          </div>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}

/** 重推配置结果报告。 */
export function RedeployReportModal({
  report,
  isOpen,
  onClose,
}: {
  report: NodeRedeployReport | null;
  isOpen: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const failed = report?.tunnels.failed ?? [];
  return (
    <Modal isOpen={isOpen} placement="center" size="md" onClose={onClose}>
      <ModalContent>
        <ModalHeader closable>
          <span className="text-base font-semibold">{t("重推配置报告")}</span>
        </ModalHeader>
        <ModalBody className="space-y-2 pt-1">
          {report?.offline && (
            <div className="flex items-start gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2.5 text-xs text-warning-600 dark:text-warning-300">
              <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              <span>{t("节点当前离线:恢复任务已挂起,上线后自动执行。")}</span>
            </div>
          )}
          <div className="text-xs text-default-600">
            {t("隧道重推")}:{" "}
            <span className="font-medium">
              {report ? `${report.tunnels.ok} ${t("成功")}` : "…"}
            </span>
            {failed.length > 0 && (
              <span className="text-danger">
                {" "}
                / {failed.length} {t("失败")}
              </span>
            )}
          </div>
          {failed.length > 0 && (
            <ul className="max-h-[160px] list-disc space-y-1 overflow-auto pl-4 text-xs text-danger">
              {failed.map((f) => (
                <li key={f.id}>
                  {f.name || `#${f.id}`}: {f.error}
                </li>
              ))}
            </ul>
          )}
          <div className="text-xs text-default-600">
            {t("转发恢复")}:{" "}
            {report?.forwards ? t("已触发") : report?.offline ? t("挂起") : t("失败")}
          </div>
          <div className="text-xs text-default-600">
            {t("内核恢复")}:{" "}
            {report?.kernels ? t("已触发") : report?.offline ? t("挂起") : t("失败")}
          </div>
        </ModalBody>
        <ModalFooter>
          <Button size="sm" color="primary" onPress={onClose}>
            {t("关闭")}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}

/** 节点回收站:归档列表、恢复与彻底删除。 */
export function NodeArchiveModal({
  isOpen,
  onClose,
}: {
  isOpen: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [items, setItems] = useState<NodeArchiveItem[]>([]);
  const [loading, setLoading] = useState(false);

  const reload = () => {
    setLoading(true);
    listNodeArchives()
      .then((res) => {
        if (res.code === 0) setItems(res.data ?? []);
        else toast.error(res.msg || String(res.code));
      })
      .catch((err) => toast.error(String(err)))
      .finally(() => setLoading(false));
  };

  useEffect(() => {
    if (isOpen) reload();
  }, [isOpen]);

  const restore = async (item: NodeArchiveItem) => {
    try {
      const res = await restoreNodeArchive(item.id);
      if (res.code !== 0) {
        toast.error(res.msg || String(res.code));
        return;
      }
      toast.success(t("已恢复,节点配置将自动重推"));
      reload();
    } catch (err) {
      toast.error(String(err));
    }
  };

  const purge = async (item: NodeArchiveItem) => {
    try {
      const res = await purgeNodeArchive(item.id);
      if (res.code !== 0) {
        toast.error(res.msg || String(res.code));
        return;
      }
      toast.success(t("已彻底删除"));
      reload();
    } catch (err) {
      toast.error(String(err));
    }
  };

  return (
    <Modal
      isOpen={isOpen}
      placement="center"
      size="lg"
      scrollBehavior="inside"
      onClose={onClose}
    >
      <ModalContent>
        <ModalHeader closable>
          <div className="flex items-center gap-3">
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-default-100 text-foreground">
              <Trash2 className="h-4 w-4" strokeWidth={1.75} />
            </span>
            <div>
              <div className="text-base font-semibold leading-tight">
                {t("节点回收站")}
              </div>
              <div className="mt-0.5 text-xs text-default-500">
                {t("删除的节点保留在此,可恢复全部配置或彻底删除")}
              </div>
            </div>
          </div>
        </ModalHeader>

        <ModalBody className="space-y-2 pt-1">
          {loading ? (
            <div className="flex justify-center py-6">
              <Spinner />
            </div>
          ) : items.length === 0 ? (
            <div className="py-6 text-center text-xs text-default-400">
              {t("回收站是空的")}
            </div>
          ) : (
            items.map((item) => (
              <div
                key={item.id}
                className="flex items-center justify-between gap-2 rounded-lg border border-divider/60 bg-default-50/70 px-3 py-2.5 dark:bg-default-100/20"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate text-sm font-medium">
                      {item.name}
                    </span>
                    <Chip
                      className="shrink-0"
                      color={item.kind === "inbound" ? "secondary" : "default"}
                      size="sm"
                      variant="flat"
                    >
                      {item.kind === "inbound" ? t("入站节点") : t("服务器")}
                    </Chip>
                  </div>
                  <div className="mt-0.5 text-[11px] text-default-500">
                    {"tunnels" in item.summary
                      ? `${t("隧道")} ${item.summary.tunnels} · ${t("转发")} ${item.summary.forwards} · ${t("内核")} ${item.summary.kernels}`
                      : `${t("入站")} ${item.summary.inbound} · ${t("计数器")} ${item.summary.counters} · ${t("中继")} ${item.summary.relays}`}
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  <Button size="sm" variant="light" onPress={() => restore(item)}>
                    <Undo2 className="h-3.5 w-3.5" />
                    {t("恢复")}
                  </Button>
                  <Button
                    size="sm"
                    variant="light"
                    color="danger"
                    onPress={() => purge(item)}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    {t("彻底删除")}
                  </Button>
                </div>
              </div>
            ))
          )}
        </ModalBody>

        <ModalFooter>
          <Button size="sm" color="primary" onPress={onClose}>
            {t("关闭")}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}
