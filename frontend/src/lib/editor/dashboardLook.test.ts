import { describe, it, expect } from 'vitest';
import { withLook, settingsChanges } from './dashboardLook';
import type { LayoutDashboard } from '$lib/types/layout';

const allNull = { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null };
const d = (settings?: Record<string, unknown>): LayoutDashboard =>
  ({ id: 'd1', name: 'D', path: '/d', revision: 1, tabs: [], ...(settings ? { settings } : {}) }) as LayoutDashboard;

describe('dashboard settings in the look (audit #3)', () => {
  it('withLook merges settings changes (null = inherit) and keeps the other keys; unchanged is the same object', () => {
    const a = d({ ...allNull, statusCheckTimeoutSeconds: 20 });
    expect(withLook(a, { settings: { statusCheckTimeoutSeconds: 20 } })).toBe(a);
    expect(withLook(a, { settings: {} })).toBe(a);
    const b = withLook(a, { settings: { statusChecksEnabled: false, statusCheckTimeoutSeconds: null } });
    expect(b).not.toBe(a);
    expect(b.settings).toEqual({ ...allNull, statusChecksEnabled: false });
    // A dashboard with no settings yet gets every key.
    expect(withLook(d(), { settings: { editIdleTimeoutMinutes: 0 } }).settings).toEqual({ ...allNull, editIdleTimeoutMinutes: 0 });
  });

  it('settingsChanges lists only what changed, absent and null counting as the same', () => {
    expect(settingsChanges(d(), d(allNull))).toEqual({});
    expect(settingsChanges(d({ ...allNull, statusCheckIntervalMinutes: 5 }), d({ ...allNull, statusChecksEnabled: false }))).toEqual({
      statusChecksEnabled: false, statusCheckIntervalMinutes: null
    });
  });
});
