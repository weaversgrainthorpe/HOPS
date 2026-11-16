// Saying that a copy was made big enough for what's in it (treeOps.growNewFolders, Task 41): a copy of a
// folder stored below its minimum is grown to it when it is made, never silently.
import { toast } from '$lib/stores/toast';
import type { GrownCopy } from './treeOps';

/** The words for one grown copy. */
export function grownCopyText(g: GrownCopy): string {
  return `The copy of "${g.name || 'Untitled'}" was made big enough for what's in it (now ${g.w}×${g.h}).`;
}

/** Say each grown copy (a toast each; none: nothing said). */
export function sayGrownCopies(grown: GrownCopy[]): void {
  for (const g of grown) toast.info(grownCopyText(g));
}
