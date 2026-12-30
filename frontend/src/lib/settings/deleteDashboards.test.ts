import { describe, it, expect } from 'vitest';
import { deleteDashboardsLabel, deleteDashboardsRefusal, describeDashboardsDelete } from './deleteDashboards';

const a = { id: 'a', name: 'Alpha' };
const b = { id: 'b', name: 'Beta' };

describe('Settings › Dashboards: Delete for the ticked rows (pure)', () => {
  it('the label is the ticked row\'s: "Delete" for one, "Delete N dashboards" for several', () => {
    expect(deleteDashboardsLabel(1)).toBe('Delete');
    expect(deleteDashboardsLabel(2)).toBe('Delete 2 dashboards');
    expect(deleteDashboardsLabel(12)).toBe('Delete 12 dashboards');
  });

  it('refused only while a ticked one has unsaved changes in this browser, naming it', () => {
    expect(deleteDashboardsRefusal([a, b], new Set())).toBe('');
    expect(deleteDashboardsRefusal([a, b], new Set(['x']))).toBe('');
    expect(deleteDashboardsRefusal([a, b], new Set(['b']))).toBe(
      'Can\'t delete: "Beta" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then delete the dashboards. Or untick it.'
    );
    // One ticked: the single Delete's words.
    expect(deleteDashboardsRefusal([b], new Set(['b']), 'Not deleted')).toBe(
      'Not deleted: "Beta" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then delete the dashboard.'
    );
  });

  it('the confirm: one is the single Delete\'s question; several are named, with what goes and that it can\'t be undone', () => {
    expect(describeDashboardsDelete([a])).toEqual({
      title: 'Delete "Alpha"?', message: "All its tabs, folders and tiles go with it. This can't be undone.", confirmText: 'Delete'
    });
    expect(describeDashboardsDelete([a, { id: 'c', name: '' }])).toEqual({
      title: 'Delete these 2 dashboards?',
      message: '"Alpha", "Untitled". All their tabs, folders and tiles go with them. This can\'t be undone.',
      confirmText: 'Delete 2 dashboards'
    });
  });

  it('says how many the search hides, and when it is every dashboard', () => {
    const c = { id: 'c', name: 'Gamma' };
    expect(describeDashboardsDelete([a, b, c], { hidden: 1, total: 5 }).message).toBe(
      '"Alpha", "Beta", "Gamma". Including 1 not shown by your search. All their tabs, folders and tiles go with them. This can\'t be undone.'
    );
    expect(describeDashboardsDelete([a, b, c], { hidden: 3 }).message).toMatch(/^"Alpha", "Beta", "Gamma"\. None of them is shown by your search\. /);
    expect(describeDashboardsDelete([a, b], { hidden: 2 }).message).toMatch(/\. Neither is shown by your search\. /);
    expect(describeDashboardsDelete([a], { hidden: 1 }).message).toBe("It isn't shown by your search. All its tabs, folders and tiles go with it. This can't be undone.");
    expect(describeDashboardsDelete([a, b], { total: 2 }).message).toBe(
      '"Alpha", "Beta". All their tabs, folders and tiles go with them. This can\'t be undone. That\'s every dashboard: HOPS will show "No dashboards yet" until you create or import one.'
    );
    expect(describeDashboardsDelete([a], { total: 1 }).message).toMatch(/That's every dashboard/);
    expect(describeDashboardsDelete([a, b], { total: 3 }).message).not.toMatch(/every dashboard/);
  });
});
