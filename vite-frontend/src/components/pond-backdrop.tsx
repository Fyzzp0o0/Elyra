import { useEffect, useRef } from "react";

import { mount } from "@/pond/pond.js";
import { useThemeContext } from "@/themes/context";

/**
 * PondBackdrop — ascii-pond(stqfdyr/ascii-pond)引擎的 React 外壳。
 * 字符锦鲤在整个窗口游动(跟随鼠标、点击撒鱼食);
 * 配色跟随当前主题深浅,与原版 UI 的页面底色一致。
 */
export function PondBackdrop() {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const instanceRef = useRef<ReturnType<typeof mount> | null>(null);
  const themeCtx = useThemeContext();
  const light = themeCtx.effectiveMode === "light";

  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    const inst = mount(host, {
      theme: "dark",
      species: [{ type: "koi", count: "auto", young: "auto" }],
      // 页面底色对齐原版主题:浅色接近白,深色 #111214
      palette: {
        dark: { page: [17, 18, 20], fg: [216, 219, 226], pellet: [208, 154, 62] },
        light: { page: [248, 249, 251] },
      },
    });
    instanceRef.current = inst;
    return () => {
      inst.destroy();
      instanceRef.current = null;
    };
  }, []);

  useEffect(() => {
    instanceRef.current?.setTheme(light);
  }, [light]);

  return (
    <div
      ref={hostRef}
      aria-hidden="true"
      className="pointer-events-none fixed inset-0 z-0"
    />
  );
}
