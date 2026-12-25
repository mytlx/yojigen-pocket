import type { Item } from "../mygo";

export interface BatchSelectionInput {
  prevId: string | null;
  list: Pick<Item, "id" | "fallback">[];
  userMoved: boolean;
  keepSelection: boolean;
}

export interface BatchSelectionResult {
  index: number;
  id: string | null;
}

/**
 * 决定一批搜索结果到达后的选中项。
 * - 用户尚未手动移动选择、且并非原地刷新时，始终选第 0 项，避免慢速异步结果把光标拖到低分凑数项上。
 * - 用户已经移动过选择或原地刷新列表时，尽量跟着原条目 ID 走；若原条目只是兜底项且用户没动过，仍回到第 0 项。
 */
export function resolveBatchSelection({ prevId, list, userMoved, keepSelection }: BatchSelectionInput): BatchSelectionResult {
  if (list.length === 0) return { index: 0, id: null };
  if (!userMoved && !keepSelection) {
    return { index: 0, id: list[0]?.id ?? null };
  }
  const found = prevId ? list.findIndex((it) => it.id === prevId) : -1;
  const stale = found >= 0 && !!list[found]?.fallback && !userMoved;
  const next = found >= 0 && !stale ? found : 0;
  return { index: next, id: list[next]?.id ?? null };
}
