/**
 * Default Theme
 * =============
 * This is the built-in "stock" Elyra theme.  It doesn't override any
 * components — it only declares the CSS tokens that match the colours
 * already defined in `globals.css`.  This serves as the **reference
 * implementation** that theme authors can copy and modify.
 *
 * When this theme is active, the frontend looks identical to an
 * unmodified Elyra install.
 */

import type { ThemePackage } from "../types";

const defaultTheme: ThemePackage = {
  id: "default",
  name: "默认主题",
  author: "Elyra Team",
  version: "1.0.0",
  description: "Elyra 陶纸默认主题:暖米白 / 暖炭灰,陶土橙主色",

  tokens: {
    light: {
      "--background": "#f5f3ed",
      "--foreground": "#302e29",
      "--border": "#dedad0",
      "--input": "#ccc7ba",
      "--ring": "#b55536",
      "--content1": "#fdfcf8",
      "--divider": "#e9e2d6",

      "--default-50": "#fdfcf8",
      "--default-100": "#f5f3ed",
      "--default-200": "#eeece5",
      "--default-300": "#e5dfd3",
      "--default-400": "#b5ab99",
      "--default-500": "#6b665d",
      "--default-600": "#524f47",
      "--default-700": "#3a3832",
      "--default-800": "#302e29",
      "--default-900": "#262420",

      "--primary": "#b55536",
      "--primary-foreground": "#fffaf5",
      "--primary-50": "#fbf0ea",
      "--primary-100": "#f6ded2",
      "--primary-200": "#edc0a9",
      "--primary-300": "#e2a083",
      "--primary-400": "#ce7a59",
      "--primary-500": "#b55536",
      "--primary-600": "#9f4a2c",
      "--primary-700": "#833d25",
      "--primary-800": "#69321f",
      "--primary-900": "#4e271a",

      "--secondary": "#524f47",
      "--secondary-foreground": "#ffffff",
      "--secondary-50": "#fafafa",
      "--secondary-100": "#f5f5f5",
      "--secondary-200": "#e5e5e5",
      "--secondary-300": "#d4d4d4",
      "--secondary-400": "#737373",
      "--secondary-500": "#262626",
      "--secondary-600": "#0a0a0a",
      "--secondary-700": "#0a0a0a",
      "--secondary-800": "#0a0a0a",
      "--secondary-900": "#0a0a0a",

      "--danger": "#b7403d",
      "--danger-50": "#fef2f2",
      "--danger-100": "#fee2e2",
      "--danger-200": "#fecaca",
      "--danger-300": "#fca5a5",
      "--danger-400": "#f87171",
      "--danger-500": "#ef4444",
      "--danger-600": "#dc2626",
      "--danger-700": "#b91c1c",
      "--danger-800": "#991b1b",
      "--danger-900": "#7f1d1d",

      "--success": "#668373",
      "--success-50": "#f0fdf4",
      "--success-100": "#dcfce7",
      "--success-200": "#bbf7d0",
      "--success-300": "#86efac",
      "--success-400": "#4ade80",
      "--success-500": "#22c55e",
      "--success-600": "#16a34a",
      "--success-700": "#15803d",
      "--success-800": "#166534",
      "--success-900": "#14532d",

      "--warning": "#b18b43",
      "--warning-50": "#fffbeb",
      "--warning-100": "#fef3c7",
      "--warning-200": "#fde68a",
      "--warning-300": "#fcd34d",
      "--warning-400": "#fbbf24",
      "--warning-500": "#f59e0b",
      "--warning-600": "#d97706",
      "--warning-700": "#b45309",
      "--warning-800": "#92400e",
      "--warning-900": "#78350f",
    },

    dark: {
      "--background": "#242320",
      "--foreground": "#ece9e1",
      "--border": "#48463e",
      "--input": "#615b50",
      "--ring": "#df967a",
      "--content1": "#2d2c28",
      "--divider": "#3d3b35",

      "--default-50": "#2d2c28",
      "--default-100": "#35342f",
      "--default-200": "#3d3b35",
      "--default-300": "#4b4941",
      "--default-400": "#615b50",
      "--default-500": "#b2ab9e",
      "--default-600": "#c9c3b6",
      "--default-700": "#ddd7cb",
      "--default-800": "#ece9e1",
      "--default-900": "#f2efe8",

      "--primary": "#df967a",
      "--secondary": "#b2ab9e",
      "--danger": "#e68b85",
      "--success": "#8faf98",
      "--warning": "#ccaf76",
      "--primary-foreground": "#251b16",
      "--secondary-foreground": "#242320",
      "--primary-50": "#24272e",
      "--primary-100": "#2d313a",
      "--primary-200": "#3a3f4a",
      "--primary-300": "#b8bfcc",
      "--primary-400": "#c4cad6",
      "--primary-500": "#b8bfcc",
      "--primary-600": "#a5adbc",
      "--primary-700": "#9199a8",
      "--primary-800": "#464c59",
      "--primary-900": "#2a2d33",
      "--secondary-50": "#24272e",
      "--secondary-100": "#2d313a",
      "--secondary-200": "#3a3f4a",
      "--secondary-300": "#9ea5b3",
      "--secondary-400": "#adb4c1",
      "--secondary-500": "#9ea5b3",
      "--secondary-600": "#8c93a2",
      "--secondary-700": "#7a8190",
      "--secondary-800": "#464c59",
      "--secondary-900": "#2a2d33",
      "--danger-50": "#2c181a",
      "--danger-100": "#3a1d20",
      "--danger-200": "#542529",
      "--success-50": "#14261c",
      "--success-100": "#1a3525",
      "--success-200": "#234932",
      "--warning-50": "#2b2214",
      "--warning-100": "#3a2d17",
      "--warning-200": "#523e1c",
    },
  },

  // No component/layout/page overrides — uses all defaults.
};

export default defaultTheme;
