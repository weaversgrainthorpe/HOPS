import { describe, it, expect } from 'vitest';
import { withLook, sameSettings } from './dashboardLook';
import type { TreeDashboard } from '#lib/types/layout.ts';
import type { DashSettings } from '#lib/generated/wire.ts';

const d = (settings?: DashSettings): TreeDashboard =>
  ({ id: 'd1', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [], ...(settings ? { settings } : {}) }) as TreeDashboard;

describe('dashboard settings in the look (audit #3)', () => {
  it('withLook applies the changes (null = follow the global setting: the key goes) and keeps the other keys; unchanged is the same object', () => {
    const a = d({ statusCheckTimeoutSeconds: 20 });
    expect(withLook(a, { settings: { statusCheckTimeoutSeconds: 20 } })).toBe(a);
    expect(withLook(a, { settings: {} })).toBe(a);
    const b = withLook(a, { settings: { statusChecksEnabled: false, statusCheckTimeoutSeconds: null } });
    expect(b).not.toBe(a);
    expect(b.settings).toEqual({ statusChecksEnabled: false });
    // A dashboard with no settings yet gets only the changed key.
    expect(withLook(d(), { settings: { editIdleTimeoutMinutes: 0 } }).settings).toEqual({ editIdleTimeoutMinutes: 0 });
    // Every key back to following the global one: no settings of its own at all.
    expect('settings' in withLook(b, { settings: { statusChecksEnabled: null } })).toBe(false);
  });

  it('sameSettings: absent and empty are the same; key order doesn\'t count', () => {
    expect(sameSettings(undefined, {})).toBe(true);
    expect(sameSettings({ statusCheckIntervalMinutes: 5, statusChecksEnabled: false }, { statusChecksEnabled: false, statusCheckIntervalMinutes: 5 })).toBe(true);
    expect(sameSettings({ statusCheckIntervalMinutes: 5 }, {})).toBe(false);
  });
});

describe('Admin only in the look (Task 93)', () => {
  it('on is stored as adminOnly: true, off as false (the wire type\'s yes/no); unchanged (or left out) is the same object', () => {
    const a = d();
    expect(withLook(a, { adminOnly: false })).toBe(a);
    expect(withLook(a, {})).toBe(a);
    const on = withLook(a, { adminOnly: true });
    expect(on).not.toBe(a);
    expect(on.adminOnly).toBe(true);
    expect(withLook(on, { adminOnly: true })).toBe(on);
    expect(withLook(on, { name: 'E' }).adminOnly).toBe(true);
    const off = withLook(on, { adminOnly: false });
    expect(off.adminOnly).toBe(false);
    // A stored false is off already: nothing to change.
    const storedFalse = { ...a, adminOnly: false } as TreeDashboard;
    expect(withLook(storedFalse, { adminOnly: false })).toBe(storedFalse);
  });
});
