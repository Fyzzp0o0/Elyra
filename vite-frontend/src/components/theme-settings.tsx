/**
 * ThemeSettings — 外观页的深浅模式设置
 * ===================================
 * 原主题选择器(主题包/网格/重置)已删除,只保留模式三按钮。
 */

import React from "react";
import toast from "react-hot-toast";

import { Button } from "@/shadcn-bridge/heroui/button";
import { useI18n } from "@/i18n";
import { useThemeMode, type ThemeMode } from "@/utils/theme-mode";

const MODE_OPTIONS: Array<{ value: ThemeMode; label: string }> = [
  { value: "light", label: "亮色" },
  { value: "dark", label: "暗色" },
  { value: "system", label: "跟随系统" },
];

export const ThemeSettings: React.FC = () => {
  const { mode, setMode } = useThemeMode();
  const { t } = useI18n();

  const handleModeChange = (m: ThemeMode) => {
    setMode(m);
    const label =
      m === "light" ? t("亮色") : m === "dark" ? t("暗色") : t("跟随系统");
    toast.success(t("已切换为{label}模式", { label }));
  };

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-1.5">
        {MODE_OPTIONS.map((option) => (
          <Button
            key={option.value}
            color={mode === option.value ? "primary" : "default"}
            size="sm"
            variant={mode === option.value ? "solid" : "bordered"}
            onPress={() => handleModeChange(option.value)}
          >
            {t(option.label)}
          </Button>
        ))}
      </div>
      <p className="text-xs text-default-500">
        {t("亮色为暖米白纸面,暗色为暖炭灰;跟随系统将随操作系统自动切换。")}
      </p>
    </div>
  );
};
