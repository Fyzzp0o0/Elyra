import { useEffect, useRef } from "react";

import { useThemeContext } from "@/themes/context";

/**
 * PondBackdrop — 锦鲤池塘背景层(字符锦鲤 + 水纹)。
 * 挂在应用外壳之下(z-index 固定到内容后),鱼群独立于页面数据:
 * 刷新/翻页不重置;尊重减少动效偏好,小屏自动降低密度。
 */

type Fish = {
  x: number;
  y: number;
  vx: number;
  vy: number;
  glyph: string;
  size: number;
  depth: number;
  hue: number;
  phase: number;
};

const GLYPHS = ["><", "〉", "〈", "ミ", "〜", "≋", "﹏"];

function buildFish(width: number, height: number, count: number, rnd: () => number): Fish[] {
  return Array.from({ length: count }, () => ({
    x: rnd() * width,
    y: rnd() * height,
    vx: (rnd() * 0.35 + 0.08) * (rnd() > 0.5 ? 1 : -1),
    vy: (rnd() - 0.5) * 0.22,
    glyph: GLYPHS[Math.floor(rnd() * GLYPHS.length)],
    size: 12 + Math.floor(rnd() * 14),
    depth: 0.25 + rnd() * 0.75,
    hue: rnd(),
    phase: rnd() * Math.PI * 2,
  }));
}

export function PondBackdrop() {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const themeCtx = useThemeContext();
  const dark = themeCtx.effectiveMode === "dark";

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    const reduced =
      window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;
    const isMobile = window.innerWidth < 768;

    let width = 0;
    let height = 0;
    let dpr = 1;
    let fish: Fish[] = [];
    let raf = 0;
    let running = true;
    let last = 0;

    const seed = (n: number) => () => {
      // 确定性伪随机:刷新/重挂载不改变鱼群初始布局的"性格"
      n ^= n << 13; n ^= n >>> 17; n ^= n << 5;
      return ((n < 0 ? ~n + 1 : n) % 1000) / 1000;
    };
    const rnd = seed((dark ? 7919 : 104729) + Date.now() % 997);

    const resize = () => {
      width = window.innerWidth;
      height = window.innerHeight;
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      canvas.width = Math.floor(width * dpr);
      canvas.height = Math.floor(height * dpr);
      canvas.style.width = `${width}px`;
      canvas.style.height = `${height}px`;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      fish = buildFish(width, height, isMobile ? 6 : reduced ? 4 : 11, rnd);
    };
    resize();
    window.addEventListener("resize", resize);

    const ripple = Array.from({ length: 7 }, () => ({
      x: rnd() * 100,
      y: rnd() * 100,
      speed: 0.1 + rnd() * 0.4,
      len: 4 + Math.floor(rnd() * 8),
    }));

    const draw = (t: number) => {
      if (!running) return;
      const dt = Math.min(48, t - last || 16);
      last = t;

      ctx.clearRect(0, 0, width, height);

      // 水色渐变基底(陶纸色调和,深浅两档)
      const grad = ctx.createLinearGradient(0, 0, width, height);
      if (dark) {
        grad.addColorStop(0, "#242320");
        grad.addColorStop(1, "#1f201d");
      } else {
        grad.addColorStop(0, "#f5f3ed");
        grad.addColorStop(1, "#edeae0");
      }
      ctx.fillStyle = grad;
      ctx.fillRect(0, 0, width, height);

      // 锦鲤:陶土橙/琥珀,深浅两套
      const ink = dark ? "rgba(223,150,122," : "rgba(181,85,54,";
      const inkWeak = dark ? "rgba(223,150,122,0.09)" : "rgba(181,85,54,0.08)";

      // 水纹流(字符波)
      ctx.font = "11px 'Geist Mono', monospace";
      for (const r of ripple) {
        r.x += r.speed * (dt / 1000);
        if (r.x > 105) r.x = -5;
        const y = (r.y / 100) * height;
        let line = "";
        for (let i = 0; i < r.len; i++) line += i % 2 === 0 ? "﹏" : "〜";
        ctx.fillStyle = inkWeak;
        ctx.fillText(line, (r.x / 100) * width, y);
      }

      // 鱼
      for (const f of fish) {
        f.x += f.vx * dt;
        f.y += f.vy * dt + Math.sin(t / 1200 + f.phase) * 0.04;
        if (f.x < -40) f.x = width + 30;
        if (f.x > width + 40) f.x = -30;
        if (f.y < 12) { f.y = 12; f.vy = Math.abs(f.vy); }
        if (f.y > height - 12) { f.y = height - 12; f.vy = -Math.abs(f.vy); }

        const alpha = (0.14 + f.depth * 0.2).toFixed(3);
        ctx.font = `${f.size}px 'Geist Mono', monospace`;
        ctx.fillStyle = ink + alpha + ")";
        const flip = f.vx > 0 ? 1 : -1;
        ctx.save();
        ctx.translate(f.x, f.y);
        ctx.scale(flip, 1);
        ctx.fillText(f.glyph, -f.size / 2, f.size / 3);
        ctx.restore();
      }

      if (!reduced) raf = requestAnimationFrame(draw);
    };

    if (reduced) {
      // 减少动效:只画一帧静态水纹与鱼影
      draw(0);
    } else {
      raf = requestAnimationFrame(draw);
    }

    const onVisibility = () => {
      if (document.hidden) {
        cancelAnimationFrame(raf);
      } else if (!reduced) {
        last = 0;
        raf = requestAnimationFrame(draw);
      }
    };
    document.addEventListener("visibilitychange", onVisibility);

    return () => {
      running = false;
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", resize);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [dark]);

  return (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      className="pointer-events-none fixed inset-0 z-0"
    />
  );
}
