// Settings › Dashboards: Delete for the ticked rows (Task 129). Its wording copies the editing
// ticked row's Delete (selectionActions.deleteLabel / tabActions.deleteTabsLabel and their
// confirms): "Delete" for one, "Delete 3 dashboards" for several; the confirm names them (up to
// NAMES_SHOWN, then "and N more"), and the one rule the single Delete has (a dashboard with unsaved
// changes in this browser can't be deleted) turns the button off with its reason.
import { NAMES_SHOWN } from '#lib/editor/selectionActions.ts';
import { beingEditedMessage } from '#lib/stores/editSession.ts';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

export interface NamedDashboard {
  id: string;
  name: string;
}

const nameOf = (d: NamedDashboard) => named(d.name);

/** The button's label: "Delete" for one ticked dashboard, else "Delete 3 dashboards". */
export function deleteDashboardsLabel(n: number): string {
  return n <= 1 ? 'Delete' : `Delete ${countWords(n, 'dashboard')}`;
}

/**
 * Why the ticked dashboards can't be deleted ('' = they can): one of them has unsaved changes in
 * this browser (an open edit session or a parked draft), the single Delete's rule. `lead` starts
 * the sentence: "Can't delete" while the button is off, "Not deleted" when a delete is refused.
 */
export function deleteDashboardsRefusal(
  ticked: NamedDashboard[],
  beingEdited: ReadonlySet<string>,
  lead = "Can't delete"
): string {
  const open = ticked.find((d) => beingEdited.has(d.id));
  if (!open) return '';
  const why = beingEditedMessage(open.id, nameOf(open), lead, ticked.length === 1 ? 'delete the dashboard' : 'delete the dashboards');
  return ticked.length === 1 ? why : `${why} Or untick it.`;
}

/**
 * The one confirm (pure). One dashboard: the single Delete's own question. Several: they are named
 * (up to NAMES_SHOWN, then "and N more"), with what goes with them and that it can't be undone.
 * `hidden`: how many of them the search hides (said, so none goes unseen inside "and N more").
 * `total`: how many dashboards there are (ticking every one says so, and what HOPS then shows).
 */
export function describeDashboardsDelete(
  ticked: NamedDashboard[],
  opts: { hidden?: number; total?: number } = {}
): { title: string; message: string; confirmText: string } {
  const n = ticked.length;
  const hidden = Math.min(opts.hidden ?? 0, n);
  const every = opts.total !== undefined && n >= opts.total
    ? ' That\'s every dashboard: HOPS will show "No dashboards yet" until you create or import one.'
    : '';
  if (n === 1) {
    return {
      title: `Delete "${nameOf(ticked[0])}"?`,
      message: `${hidden ? "It isn't shown by your search. " : ''}All its tabs, folders and tiles go with it. This can't be undone.${every}`,
      confirmText: 'Delete'
    };
  }
  const names = ticked.slice(0, NAMES_SHOWN).map((d) => `"${nameOf(d)}"`);
  const more = n - names.length;
  const hiddenNote = hidden ? ` ${hidden === n ? (n === 2 ? 'Neither is' : 'None of them is') : `Including ${formatCount(hidden)}`} ${hidden === n ? 'shown' : 'not shown'} by your search.` : '';
  return {
    title: `Delete these ${countWords(n, 'dashboard')}?`,
    message: `${names.join(', ')}${more > 0 ? ` and ${formatCount(more)} more` : ''}.${hiddenNote} All their tabs, folders and tiles go with them. This can't be undone.${every}`,
    confirmText: `Delete ${countWords(n, 'dashboard')}`
  };
}
