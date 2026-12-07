// Saying that a copy was made big enough for what's in it (treeOps.growNewFolders, Task 41): a copy of a
// folder stored below its minimum is grown to it when it is made, never silently.
import { toast } from '$lib/stores/toast';
import type { GrownCopy } from './treeOps';
import { named } from '$lib/utils/untitled';

/** The words for one grown copy. */
export function grownCopyText(g: GrownCopy): string {
  return `The copy of "${named(g.name)}" was made big enough for what's in it (now ${g.w}×${g.h}).`;
}

/**
 * The words for several grown copies at once (a duplicated tab can hold many): one sentence naming
 * up to two, then how many more. One copy: grownCopyText.
 */
export function grownCopiesText(grown: GrownCopy[]): string {
  if (grown.length === 1) return grownCopyText(grown[0]);
  const names = grown.map((g) => `"${named(g.name)}"`);
  const list = grown.length <= 3
    ? `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
    : `${names.slice(0, 2).join(', ')} and ${grown.length - 2} more`;
  return `The copies of ${list} were made big enough for what's in them.`;
}

/** Say the grown copies in one toast (none: nothing said). */
export function sayGrownCopies(grown: GrownCopy[]): void {
  if (grown.length > 0) toast.info(grownCopiesText(grown));
}
