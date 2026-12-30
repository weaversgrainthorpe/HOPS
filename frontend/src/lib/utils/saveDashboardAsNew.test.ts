import { describe, it, expect, vi, afterEach } from 'vitest';
import { saveDashboardAsNew } from './api';
import { READ_FORMAT, WIRE_DASHBOARD_ANSWER_ONLY } from '#lib/generated/wire.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

// Phase 3.9 b11: the conflict banner's "Save as a new dashboard" sends the whole draft to POST /api/dashboards as a
// save sends it ({format, dashboard}), with exactly the answer-only fields left out (the generated list), and no
// export file or import around it.
afterEach(() => vi.unstubAllGlobals());

const draft = (): TreeDashboard =>
  ({
    id: 'd', name: 'Lab', path: '/lab', position: 2, revision: 7, adminOnly: false,
    display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }]
  }) as TreeDashboard;

function answering(body: unknown) {
  const fetch = vi.fn().mockImplementation(async () => {
    const text = JSON.stringify(body);
    const r = {
      ok: true, status: 200, url: 'http://hops.example.com/api/dashboards', headers: new Headers({ 'Content-Type': 'application/json' }),
      text: async () => text, json: async () => JSON.parse(text), clone: () => r
    };
    return r;
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

describe('saveDashboardAsNew', () => {
  it('posts the draft as a save sends it, without the answer-only fields', async () => {
    const fetch = answering({ id: 'n1', name: 'Lab (2)', path: '/lab-2', revision: 1 });
    const made = await saveDashboardAsNew(draft());
    expect(made).toMatchObject({ id: 'n1', name: 'Lab (2)', path: '/lab-2', revision: 1 });
    expect(fetch).toHaveBeenCalledTimes(1);
    const [url, init] = fetch.mock.calls[0];
    expect(String(url)).toMatch(/\/api\/dashboards$/);
    expect(init.method).toBe('POST');
    const sent = JSON.parse(init.body);
    expect(Object.keys(sent).sort()).toEqual(['dashboard', 'format']);
    expect(sent.format).toBe(READ_FORMAT);
    for (const k of WIRE_DASHBOARD_ANSWER_ONLY) expect(sent.dashboard).not.toHaveProperty(k);
    expect(sent.dashboard).toMatchObject({ id: 'd', name: 'Lab', path: '/lab', tabs: [{ id: 't1', name: 'One' }] });
  });

  it('refuses, sending nothing, a dashboard that is only an index entry', async () => {
    const fetch = answering({});
    await expect(saveDashboardAsNew({ ...draft(), partial: true } as unknown as TreeDashboard)).rejects.toThrow(/not the whole dashboard/);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("an answer that doesn't say what was made is not taken as done", async () => {
    answering({ revision: 1 });
    await expect(saveDashboardAsNew(draft())).rejects.toThrow("HOPS didn't confirm the save. Reload the page to check your change is there.");
  });
});
