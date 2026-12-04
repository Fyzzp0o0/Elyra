/**
 * theme-mode — 轻量深浅模式(替代原主题系统)
 * ============================================
 * 只做一件事:维护 `light / dark / system` 三态并落到
 * `<html class="dark">`。色板令牌由 globals.css 的 :root/.dark 定义。
 */

import { useSyncExternalStore } from "react";

export type ThemeMode = "light" | "dark" | "system";

const STORAGE_KEY = "elyra:theme";
const MEDIA = "(prefers-color-scheme: dark)";

let mode: ThemeMode = readMode();
let listeners = new Set<() => void>();
let mediaQuery: MediaQueryList | null = null;
let systemListener: (() => void) | null = null;

function readMode(): ThemeMode {
  try {
    const v = localStorage.getItem(STORAGE_KEY);
    if (v === "light" || v === "dark" || v === "system") return v;
  } catch {
    /* storage unavailable */
  }
  return "system";
}

export function getEffectiveMode(): "light" | "dark" {
  if (mode === "system") {
    return window.matchMedia?.(MEDIA).matches ? "dark" : "light";
  }
  return mode;
}

function applyClass() {
  const dark = getEffectiveMode() === "dark";
  document.documentElement.classList.toggle("dark", dark);
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
}

/** 系统偏好变化时(仅 system 模式)重算。 */
function watchSystem() {
  if (mode === "system" && !mediaQuery) {
    mediaQuery = window.matchMedia(MEDIA);
    systemListener = () => {
      applyClass();
      snapshotRev += 1;
      listeners.forEach((l) => l());
    };
    mediaQuery.addEventListener?.("change", systemListener);
  }
  if (mode !== "system" && mediaQuery) {
    if (systemListener) mediaQuery.removeEventListener?.("change", systemListener);
    systemListener = null;
    mediaQuery = null;
  }
}

function saveMode(next: ThemeMode) {
  mode = next;
  try {
    localStorage.setItem(STORAGE_KEY, next);
  } catch {
    /* storage unavailable */
  }
  watchSystem();
  applyClass();
  snapshotRev += 1;
  listeners.forEach((l) => l());
}

export function setMode(next: ThemeMode) {
  saveMode(next);
}

let inited = false;
/** 模块加载时即同步应用一次,避免首屏闪烁。 */
export function initThemeMode() {
  if (inited) return;
  inited = true;
  mode = readMode();
  watchSystem();
  applyClass();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

let snapshotRev = 0;
const getSnapshot = () => snapshotRev;

/** React hook:返回当前模式与切换方法。 */
export function useThemeMode() {
  useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
  return {
    mode,
    effectiveMode: getEffectiveMode(),
    setMode,
  };
}
