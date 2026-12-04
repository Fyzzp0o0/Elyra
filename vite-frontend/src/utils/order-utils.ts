// 批量移动选中项:上移/下移/置顶/置底(参照 MMWX 的批量排序模块)。
export type OrderMoveMode = "top" | "up" | "down" | "bottom";

export function applyOrderMoves(
  ids: number[],
  selected: Set<number>,
  mode: OrderMoveMode,
): number[] {
  const next = [...ids];
  const isSel = (i: number) => selected.has(next[i]);

  switch (mode) {
    case "top": {
      const chosen = next.filter((id) => selected.has(id));
      const rest = next.filter((id) => !selected.has(id));
      return [...chosen, ...rest];
    }
    case "bottom": {
      const chosen = next.filter((id) => selected.has(id));
      const rest = next.filter((id) => !selected.has(id));
      return [...rest, ...chosen];
    }
    case "up": {
      for (let i = 1; i < next.length; i++) {
        if (isSel(i) && !isSel(i - 1)) {
          [next[i - 1], next[i]] = [next[i], next[i - 1]];
        }
      }
      return next;
    }
    case "down": {
      for (let i = next.length - 2; i >= 0; i--) {
        if (isSel(i) && !isSel(i + 1)) {
          [next[i + 1], next[i]] = [next[i], next[i + 1]];
        }
      }
      return next;
    }
  }
}
