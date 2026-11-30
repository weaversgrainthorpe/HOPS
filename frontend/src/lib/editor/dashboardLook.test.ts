import { describe, it, expect } from 'vitest';
import { withLook, settingsChanges } from './dashboardLook';
import type { LayoutDashboard } from '$lib/types/layout';

const allNull = { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null };
const d = (settings?: Record<string, unknown>): LayoutDashboard =>
  ({ id: 'd1', name: 'D', path: '/d', position: 0, revision: 1, tabs: [], ...(settings ? { settings } : {}) }) as LayoutDashboard;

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

describe('Admin only in the look (Task 93)', () => {
  it('on is stored as adminOnly: true, off as no key; unchanged (or left out) is the same object', () => {
    const a = d();
    expect(withLook(a, { adminOnly: false })).toBe(a);
    expect(withLook(a, {})).toBe(a);
    const on = withLook(a, { adminOnly: true });
    expect(on).not.toBe(a);
    expect(on.adminOnly).toBe(true);
    expect(withLook(on, { adminOnly: true })).toBe(on);
    expect(withLook(on, { name: 'E' }).adminOnly).toBe(true);
    const off = withLook(on, { adminOnly: false });
    expect('adminOnly' in off).toBe(false);
    // A stored false is off already: nothing to change.
    const storedFalse = { ...a, adminOnly: false } as LayoutDashboard;
    expect(withLook(storedFalse, { adminOnly: false })).toBe(storedFalse);
  });
});
