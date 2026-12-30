import { get } from 'svelte/store';
import { TreeOpError } from './treeOps';
import { isDirtySession, session } from '#lib/stores/editSession.ts';
import { toast } from '#lib/stores/toast.ts';
import { afterPageFault } from '#lib/utils/reportWhere.ts';

/**
 * Something in the editor broke outside a change to the draft (apply says those itself). `what` is what couldn't be done,
 * without a full stop. A refusal of HOPS's own (TreeOpError) keeps its reason; any other error is the program's own text,
 * which goes to the browser's console only, and the message says what to do: save first when a reload would lose changes.
 * That one has steps to follow, so it stays until closed.
 * The session itself is asked, not the derived `dirty`: that one can be a step behind while the session is telling its
 * subscribers of an Undo or Redo.
 */
export function sayFailed(what: string, err: unknown): void {
  console.error(what, err);
  if (err instanceof TreeOpError) toast.error(`${what}: ${err.message}`);
  else toast.error(`${what}. ${afterPageFault(isDirtySession(get(session)))}`, 0);
}
