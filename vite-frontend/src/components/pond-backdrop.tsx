import { useEffect, useRef } from "react";

import { mount } from "@/pond/pond.js";
import { useThemeContext } from "@/themes/context";

/**
 * PondBackdrop — ascii-pond(stqfdyr/ascii-pond)引擎的 React 外壳。
 * 字符锦鲤在整个窗口游动,鼠标靠近会游过来、点击水面撒鱼食;
 * 配色跟随陶纸主题(暖米白/暖炭灰),深浅切换即时生效。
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
      // 陶纸色板:页面底色与主题令牌一致(#F5F3ED / #242320)
      palette: {
        dark: { page: [36, 35, 32], pellet: [223, 150, 122] },
        // 浅色:加深鱼墨与瓦片对比,让鱼在白纸卡片下依然清晰可见
        light: {
          page: [245, 243, 237],
          ink: 0.62,
          tile: [0.66, 0.92],
          alpha: 0.96,
          shadowAlpha: 0.32,
        },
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
