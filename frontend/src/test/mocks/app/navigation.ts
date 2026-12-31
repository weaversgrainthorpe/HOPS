import { onMount } from 'svelte';

// Mock for $app/navigation used in tests (tests that assert on calls vi.mock it).
export async function goto(_url: string | URL, _opts?: unknown): Promise<void> {}
export function beforeNavigate(_cb: unknown): void {}
export function afterNavigate(_cb: unknown): void {}

interface Snapshot { capture: () => unknown; restore: (value: unknown) => void }
/** What the mounted components keep for the browser's Back (a test takes and gives the values itself). */
export const snapshots = new Set<Snapshot>();
export function snapshot(options: Snapshot): void {
  onMount(() => {
    snapshots.add(options);
    return () => snapshots.delete(options);
  });
}
