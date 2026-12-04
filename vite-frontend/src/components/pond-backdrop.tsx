import { useEffect, useRef, useState } from "react";

import { mount } from "@/pond/pond.js";
import { useThemeMode } from "@/utils/theme-mode";

const CONFIG_PREFIX = "vite_config_";

function pondConfig(name: string, fallback: string): string {
  try {
    return localStorage.getItem(CONFIG_PREFIX + name) ?? fallback;
  } catch {
    return fallback;
  }
}

/** 密度:少 6 条 / 标准 auto / 多 24 条。 */
function fishCount(density: string): number | "auto" {
  if (density === "low") return 6;
  if (density === "high") return 24;
  return "auto";
}

/**
 * PondBackdrop — ascii-pond 引擎外壳:全窗口游鱼(跟随鼠标/点击撒食)。
 * 密度与饵料色读设置项 pond_fish_density / pond_pellet_color,保存后
 * 自动生效(监听 site-config-updated)。
 */
export function PondBackdrop() {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const instanceRef = useRef<ReturnType<typeof mount> | null>(null);
  const { effectiveMode } = useThemeMode();
  const light = effectiveMode === "light";
  const [configRev, setConfigRev] = useState(0);

  useEffect(() => {
    const onChange = () => setConfigRev((n) => n + 1);
    window.addEventListener("site-config-updated", onChange);
    return () => window.removeEventListener("site-config-updated", onChange);
  }, []);

  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;
    const density = pondConfig("pond_fish_density", "auto");
    const pellet = pondConfig("pond_pellet_color", "");
    const paletteDark = { page: [17, 18, 20], fg: [216, 219, 226] } as Record<string, number[]>;
    const paletteLight = { page: [248, 249, 251] } as Record<string, number[]>;
    const rgb = /^#?([0-9a-fA-F]{6})$/.exec(pellet.trim());
    if (rgb) {
      const hex = rgb[1];
      const p = [
        parseInt(hex.slice(0, 2), 16),
        parseInt(hex.slice(2, 4), 16),
        parseInt(hex.slice(4, 6), 16),
      ];
      paletteDark.pellet = p;
      paletteLight.pellet = p;
    }
    const inst = mount(host, {
      theme: light ? "light" : "dark",
      species: [{ type: "koi", count: fishCount(density), young: "auto" }],
      palette: { dark: paletteDark, light: paletteLight },
    });
    instanceRef.current = inst;
    return () => {
      inst.destroy();
      instanceRef.current = null;
    };
  }, [configRev]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    instanceRef.current?.setTheme(light);
  }, [light]);

  return (
    <div
      ref={hostRef}
      aria-hidden="true"
      className="pointer-events-none fixed inset-0 z-40"
    />
  );
}
