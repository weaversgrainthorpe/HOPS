import { formatCount } from '#lib/utils/formatCount.ts';
// Which discovery results a selection action applies to. Only rows the admin
// can see count: a tick on a row hidden by the search is kept (clearing the
// search shows it still ticked) but is never counted or promoted while hidden.

export interface SelectableRow {
  id: number;
  /** Already a tile (a tile has its address): read-only, never added again. */
  added: boolean;
}

function isOpen(r: SelectableRow): boolean {
  return !r.added;
}

/** Ticked rows among the rows shown that aren't tiles yet. These are what Add adds. */
export function promotableRows<T extends SelectableRow>(
  visible: readonly T[],
  selected: Record<number, boolean>
): T[] {
  return visible.filter((r) => selected[r.id] && isOpen(r));
}

/** Ticked rows that aren't tiles yet and that the search hides. */
export function hiddenTickedCount(
  all: readonly SelectableRow[],
  visible: readonly SelectableRow[],
  selected: Record<number, boolean>
): number {
  const shown = new Set(visible.map((r) => r.id));
  return all.reduce((n, r) => n + (!shown.has(r.id) && selected[r.id] && isOpen(r) ? 1 : 0), 0);
}

/** The plain line beside Tick all when the search hides ticked rows (any scan, Task 74). Empty when none. */
export function hiddenTickedMessage(n: number): string {
  if (n <= 0) return '';
  return n === 1
    ? "1 ticked result is hidden by the search and won't be added."
    : `${formatCount(n)} ticked results are hidden by the search and won't be added.`;
}
