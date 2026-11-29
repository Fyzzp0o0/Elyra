import type { Dispatch, SetStateAction } from "react";

import { useEffect, useRef, useState } from "react";
import { Check, Copy, Info, Terminal } from "lucide-react";

import { useI18n } from "@/i18n";
import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
} from "@/shadcn-bridge/heroui/modal";
import { Chip } from "@/shadcn-bridge/heroui/chip";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { type ReleaseChannel } from "@/api";

export interface InstallCommands {
  script: string;
}

export interface InstallCommandModalProps {
  currentNodeName: string;
  handleCopyCommand: (command: string) => Promise<boolean | void>;
  installCommands: InstallCommands;
  installCommandModal: boolean;
  setInstallCommandModal: Dispatch<SetStateAction<boolean>>;
}

const INLINE_CODE =
  "rounded bg-default-200/70 px-1 py-0.5 font-mono text-[11px] text-foreground dark:bg-default-100";

/** The command that installs the agent on a node: install.sh as a systemd service. */
export function InstallCommandModal({
  currentNodeName,
  handleCopyCommand,
  installCommands,
  installCommandModal,
  setInstallCommandModal,
}: InstallCommandModalProps) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  const copiedTimerRef = useRef<number | null>(null);

  useEffect(() => {
    if (installCommandModal) {
      setCopied(false);
    }
  }, [installCommandModal]);

  useEffect(() => {
    return () => {
      if (copiedTimerRef.current !== null) {
        window.clearTimeout(copiedTimerRef.current);
      }
    };
  }, []);

  const command = installCommands.script;

  const onCopy = async () => {
    const ok = await handleCopyCommand(command);

    if (ok !== false) {
      setCopied(true);
      if (copiedTimerRef.current !== null) {
        window.clearTimeout(copiedTimerRef.current);
      }
      copiedTimerRef.current = window.setTimeout(() => setCopied(false), 2000);
    }
  };

  const shellLabel = "bash · root";

  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isOpen={installCommandModal}
      placement="center"
      scrollBehavior="inside"
      size="lg"
      onClose={() => setInstallCommandModal(false)}
    >
      <ModalContent>
        <ModalHeader closable>
          <div className="flex items-center gap-3">
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-default-100 text-foreground dark:bg-default-100/70">
              <Terminal className="h-4 w-4" strokeWidth={1.75} />
            </span>
            <div className="min-w-0">
              <div className="text-base font-semibold leading-tight text-foreground">
                {t("安装命令")}
              </div>
              <div className="mt-0.5 truncate text-xs font-normal text-default-500">
                {currentNodeName}
              </div>
            </div>
          </div>
        </ModalHeader>

        <ModalBody className="space-y-3.5 pt-1">
          <p className="text-xs leading-relaxed text-default-500 sm:text-[13px]">
            {t("在服务器上以")} <code className={INLINE_CODE}>root</code>{" "}
            {t("执行，安装为")}{" "}
            <code className={INLINE_CODE}>systemd / OpenRC</code> {t("服务")}
          </p>

          {/* Terminal code container */}
          <div className="overflow-hidden rounded-xl border border-zinc-800/90 bg-zinc-950 text-zinc-100 shadow-xs">
            <div className="flex items-center justify-between gap-2 border-b border-white/10 bg-white/[0.04] px-3.5 py-2">
              <div className="flex min-w-0 items-center gap-2">
                <span className="font-mono text-xs text-emerald-400">$</span>
                <span className="truncate font-mono text-[11px] text-zinc-400">
                  {shellLabel}
                </span>
              </div>
              <button
                className={`inline-flex shrink-0 items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                  copied
                    ? "bg-emerald-500/20 text-emerald-300"
                    : "bg-white/10 text-zinc-200 hover:bg-white/15 hover:text-white"
                }`}
                type="button"
                onClick={onCopy}
              >
                {copied ? (
                  <>
                    <Check className="h-3.5 w-3.5" />
                    <span>{t("已复制")}</span>
                  </>
                ) : (
                  <>
                    <Copy className="h-3.5 w-3.5" />
                    <span>{t("复制")}</span>
                  </>
                )}
              </button>
            </div>
            <div className="max-h-[240px] overflow-auto px-4 py-3.5 desktop-scrollbar">
              <pre className="m-0 select-all whitespace-pre-wrap break-all font-mono text-[12.5px] leading-relaxed text-zinc-100">
                <code>{command}</code>
              </pre>
            </div>
          </div>

          <div className="flex gap-2.5 rounded-xl border border-divider/60 bg-default-50/70 px-3.5 py-2.5 text-xs leading-relaxed text-default-500 dark:bg-default-100/20">
            <Info className="mt-0.5 h-3.5 w-3.5 shrink-0 text-default-400" />
            <ul className="list-disc space-y-1 pl-3.5">
              <li>
                {t("数据保存在宿主机")}{" "}
                <code className={INLINE_CODE}>/etc/flyx-agent</code>{" "}
                {t("（旧安装沿用原目录）；安装为系统服务")}{" "}
                <code className={INLINE_CODE}>flyx-agent</code>
                {t("。")}
              </li>
              <li>
                {t(
                  "面板一键升级会替换程序并自动重启服务，重新执行安装命令同样可完成升级。",
                )}
              </li>
              <li>
                {t("无需 Docker；需要 systemd（或 Alpine 的 OpenRC）环境。")}
              </li>
            </ul>
          </div>
        </ModalBody>

        <ModalFooter className="items-center justify-between gap-2 pt-2">
          <span className="hidden text-[11px] text-default-400 sm:inline">
            {t("点击代码块可全选，支持手动复制")}
          </span>
          <div className="ml-auto flex items-center gap-2">
            <Button
              size="sm"
              variant="light"
              onPress={() => setInstallCommandModal(false)}
            >
              {t("关闭")}
            </Button>
            <Button
              className="gap-1.5"
              color="primary"
              size="sm"
              startContent={
                copied ? (
                  <Check className="h-3.5 w-3.5" />
                ) : (
                  <Copy className="h-3.5 w-3.5" />
                )
              }
              onPress={onCopy}
            >
              {copied ? t("已复制") : t("复制命令")}
            </Button>
          </div>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}

export interface UpgradeNodeModalProps {
  handleConfirmUpgrade: () => Promise<void>;
  releases: {
    version: string;
    name: string;
    publishedAt: string;
    prerelease: boolean;
    channel: ReleaseChannel;
  }[];
  releasesLoading: boolean;
  selectedIds: Set<number>;
  selectedVersion: string;
  setSelectedVersion: Dispatch<SetStateAction<string>>;
  setUpgradeModalOpen: Dispatch<SetStateAction<boolean>>;
  upgradeModalOpen: boolean;
  upgradeTarget: "single" | "batch";
}

/** Pick a version and upgrade the agent on one or more nodes. */
export function UpgradeNodeModal({
  handleConfirmUpgrade,
  releases,
  releasesLoading,
  selectedIds,
  selectedVersion,
  setSelectedVersion,
  setUpgradeModalOpen,
  upgradeModalOpen,
  upgradeTarget,
}: UpgradeNodeModalProps) {
  const { t } = useI18n();

  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isOpen={upgradeModalOpen}
      placement="center"
      scrollBehavior="inside"
      size="md"
      onOpenChange={setUpgradeModalOpen}
    >
      <ModalContent>
        {(onClose) => (
          <>
            <ModalHeader className="flex flex-col gap-1">
              <h2 className="text-lg font-semibold">
                {upgradeTarget === "batch"
                  ? t("批量升级 ({count} 个服务器)", {
                      count: selectedIds.size,
                    })
                  : t("升级服务器")}
              </h2>
            </ModalHeader>
            <ModalBody>
              {releasesLoading ? (
                <div className="flex justify-center py-8">
                  <Spinner size="lg" />
                </div>
              ) : (
                <div className="space-y-4">
                  <Select
                    label={t("选择版本")}
                    placeholder={t("留空则使用最新版本")}
                    selectedKeys={selectedVersion ? [selectedVersion] : []}
                    onSelectionChange={(keys) => {
                      const selected = Array.from(keys)[0] as string;

                      setSelectedVersion(selected || "");
                    }}
                  >
                    {releases.map((r) => (
                      <SelectItem key={r.version} textValue={r.version}>
                        <div className="flex items-center justify-between">
                          <span>{r.version}</span>
                          <span className="text-xs text-default-400">
                            {r.publishedAt
                              ? new Date(r.publishedAt).toLocaleDateString()
                              : ""}
                            {r.channel === "dev" && (
                              <Chip
                                className="ml-1 shrink-0 whitespace-nowrap"
                                color="warning"
                                size="sm"
                                variant="flat"
                              >
                                {t("测试")}
                              </Chip>
                            )}
                          </span>
                        </div>
                      </SelectItem>
                    ))}
                  </Select>
                  <p className="text-sm text-default-500">
                    {selectedVersion
                      ? t("将升级到版本 {version}", {
                          version: selectedVersion,
                        })
                      : t("未选择版本，将自动使用最新版")}
                  </p>
                </div>
              )}
            </ModalBody>
            <ModalFooter>
              <Button variant="light" onPress={onClose}>
                {t("取消")}
              </Button>
              <Button
                color="warning"
                isDisabled={releasesLoading}
                onPress={handleConfirmUpgrade}
              >
                {t("升级")}
              </Button>
            </ModalFooter>
          </>
        )}
      </ModalContent>
    </Modal>
  );
}
