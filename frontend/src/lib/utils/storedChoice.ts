// A choice kept in this browser (localStorage) by a store that every page loads: the theme and the text size.
// Storage can be missing or throw on any touch (private windows, blocked site data): then a choice simply lasts
// for this page load, as Home/Away does (stores/awayMode.ts).

/** What storage wouldn't take, kept for this page load. */
const unstored = new Map<string, string>();

/** The choice kept under `key`, or null when there is none (or this browser keeps none). */
export function storedChoice(key: string): string | null {
  try {
    return unstored.get(key) ?? localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function rememberChoice(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
    unstored.delete(key);
  } catch {
    unstored.set(key, value);
  }
}
