/**
 * ThemeProvider — 轻量入口
 * ========================
 * 原主题系统(主题包/registry/context)已删除;这里只确保
 * 深浅模式在首次渲染前同步应用(纯 dark class 切换)。
 */

import React from "react";

import { initThemeMode } from "@/utils/theme-mode";

initThemeMode();

interface ThemeProviderProps {
  children: React.ReactNode;
}

export const ThemeProvider: React.FC<ThemeProviderProps> = ({ children }) => {
  return <>{children}</>;
};
