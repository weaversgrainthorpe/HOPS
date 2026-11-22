// Settings › Dashboards: Delete for the ticked rows (Task 129). Its wording copies the editing
// selection bar's Delete (selectionActions.deleteLabel / tabActions.deleteTabsLabel and their
// confirms): "Delete" for one, "Delete 3 dashboards" for several; the confirm names them (up to
// NAMES_SHOWN, then "and N more"), and the one rule the single Delete has (a dashboard with unsaved
// changes in this browser can't be deleted) turns the button off with its reason.
import { NAMES_SHOWN } from '$lib/editor/selectionActions';
import { beingEditedMessage } from '$lib/stores/editSession';

export interface NamedDashboard {
  id: string;
  name: string;
}

const nameOf = (d: NamedDashboard) => d.name || 'Untitled';

/** The button's label: "Delete" for one ticked dashboard, else "Delete 3 dashboards". */
export function deleteDashboardsLabel(n: number): string {
  return n <= 1 ? 'Delete' : `Delete ${n} dashboards`;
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
  const why = beingEditedMessage(lead, nameOf(open), ticked.length === 1 ? 'delete the dashboard' : 'delete the dashboards');
  return ticked.length === 1 ? why : `${why} Or untick it.`;
}

/**
 * The one confirm (pure). One dashboard: the single Delete's own question. Several: they are named
 * (up to NAMES_SHOWN, then "and N more"), with what goes with them and that it can't be undone.
 */
export function describeDashboardsDelete(ticked: NamedDashboard[]): { title: string; message: string; confirmText: string } {
  if (ticked.length === 1) {
    return {
      title: `Delete "${nameOf(ticked[0])}"?`,
      message: "All its tabs, folders and tiles go with it. This can't be undone.",
      confirmText: 'Delete'
    };
  }
  const n = ticked.length;
  const names = ticked.slice(0, NAMES_SHOWN).map((d) => `"${nameOf(d)}"`);
  const more = n - names.length;
  return {
    title: `Delete these ${n} dashboards?`,
    message: `${names.join(', ')}${more > 0 ? ` and ${more} more` : ''}. All their tabs, folders and tiles go with them. This can't be undone.`,
    confirmText: `Delete ${n} dashboards`
  };
}
