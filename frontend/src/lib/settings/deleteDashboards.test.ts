import { describe, it, expect } from 'vitest';
import { deleteDashboardsLabel, deleteDashboardsRefusal, describeDashboardsDelete } from './deleteDashboards';

const a = { id: 'a', name: 'Alpha' };
const b = { id: 'b', name: 'Beta' };

describe('Settings › Dashboards: Delete for the ticked rows (pure)', () => {
  it('the label is the selection bar\'s: "Delete" for one, "Delete N dashboards" for several', () => {
    expect(deleteDashboardsLabel(1)).toBe('Delete');
    expect(deleteDashboardsLabel(2)).toBe('Delete 2 dashboards');
    expect(deleteDashboardsLabel(12)).toBe('Delete 12 dashboards');
  });

  it('refused only while a ticked one has unsaved changes in this browser, naming it', () => {
    expect(deleteDashboardsRefusal([a, b], new Set())).toBe('');
    expect(deleteDashboardsRefusal([a, b], new Set(['x']))).toBe('');
    expect(deleteDashboardsRefusal([a, b], new Set(['b']))).toBe(
      'Can\'t delete: "Beta" has unsaved changes in this browser. Open it, click Save or Discard in the bottom toolbar, then delete the dashboards. Or untick it.'
    );
    // One ticked: the single Delete's words.
    expect(deleteDashboardsRefusal([b], new Set(['b']), 'Not deleted')).toBe(
      'Not deleted: "Beta" has unsaved changes in this browser. Open it, click Save or Discard in the bottom toolbar, then delete the dashboard.'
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
});
