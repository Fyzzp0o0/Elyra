declare module "@/pond/pond.js" {
  export const SPECIES: Record<string, unknown>;
  export const DARK: Record<string, unknown>;
  export const LIGHT: Record<string, unknown>;
  export class Pond {
    avoid: unknown;
    width: number;
    height: number;
  }
  export class PondRenderer {
    constructor(canvas: HTMLCanvasElement, themes: unknown);
    setTheme(isLight: boolean, at?: unknown): void;
  }
  export interface PondMountOptions {
    species?: Array<string | { type: string; count?: number | "auto"; young?: number | "auto" }>;
    theme?: "auto" | "dark" | "light";
    avoid?: string | null;
    ignore?: string;
    feed?: boolean;
    fixed?: boolean;
    speed?: number;
    palette?: { dark?: Record<string, unknown>; light?: Record<string, unknown> };
    onFrame?: ((instance: unknown) => void) | null;
    pond?: Pond | null;
  }
  export interface PondInstance {
    pond: Pond;
    renderer: PondRenderer;
    canvas: HTMLCanvasElement;
    feed(x: number, y: number): void;
    setTheme(isLight: boolean, at?: unknown): void;
    measure(): void;
    destroy(): void;
  }
  export function mount(
    target: HTMLElement | HTMLCanvasElement,
    options?: PondMountOptions,
  ): PondInstance;
}
