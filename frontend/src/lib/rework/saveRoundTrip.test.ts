import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import cases from '../../../../backend/internal/api/testdata/read_cases.generated.json';
import { READ_FORMAT, WIRE_DASHBOARD_ANSWER_ONLY } from '#lib/generated/wire.ts';
import { config, loadConfig, layoutStale } from '#lib/stores/config.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { session, begin, apply, undo, save, dirty, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { updateTab } from '#lib/editor/treeOps.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

// Review 4, finding 6 (step 16 through the real path): each fixture dashboard as the server reads it goes through
// what feeds a save: GET /api/config into the config store (loadConfig), the edit session's start (begin), and its
// save (save → saveDashboard → PUT). Not edited, or edited and undone, nothing is sent (an unchanged draft isn't
// dirty). With one change (a tab renamed), the PUT body's dashboard is the read less the read's own fields
// (WIRE_DASHBOARD_ANSWER_ONLY) with that one change, byte for byte: nothing else on the way adds, drops, fills or
// reorders anything.

type Obj = Record<string, unknown>;
const answerOnly: readonly string[] = WIRE_DASHBOARD_ANSWER_ONLY;

const fixtures = (cases as { fixture: string; wire: TreeDashboard[] }[]).flatMap((c) =>
  c.wire.filter((d) => d.tabs.length > 0).map((d): [string, TreeDashboard[], TreeDashboard] => [`${c.fixture} ${d.id}`, c.wire, d]));

let puts: { url: string; body: string }[] = [];

function serve(dashboards: TreeDashboard[]) {
  puts = [];
  const answer = { format: READ_FORMAT, configRevision: 'r1', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards };
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = (init?.method ?? 'GET').toUpperCase();
    let body: unknown = answer;
    if (method === 'PUT') {
      puts.push({ url, body: String(init?.body) });
      const sent = JSON.parse(String(init?.body)) as { revision: number };
      body = { revision: sent.revision + 1 };
    } else if (!String(url).startsWith('/api/config')) {
      body = {};
    }
    return { ok: true, status: 200, text: async () => JSON.stringify(body), json: async () => body, headers: new Headers() } as unknown as Response;
  }));
}

function lessAnswerOnly(d: TreeDashboard): Obj {
  return Object.fromEntries(Object.entries(JSON.parse(JSON.stringify(d)) as Obj).filter(([k]) => !answerOnly.includes(k)));
}

beforeEach(() => {
  resetEditSessionForTests();
  layoutStale.set(false);
  config.set(null);
  isAuthenticated.set(true);
});
afterEach(() => vi.unstubAllGlobals());

describe('read, edit, save through the config store and the edit session (review 4, finding 6)', () => {
  it('has fixtures to run', () => {
    expect(fixtures.length).toBeGreaterThan(5);
  });

  it.each(fixtures)('%s', async (_name, all, d0) => {
    serve(all);
    await loadConfig();
    expect(get(config)?.dashboards.length).toBe(all.length);

    // Not edited: nothing is sent.
    begin(d0.id);
    expect(get(session)?.dashboardId).toBe(d0.id);
    expect(await save()).toBe('saved');
    expect(puts).toEqual([]);

    // One change, then Undo: not dirty, nothing is sent.
    const tab = d0.tabs[0];
    expect(apply('rename', (d) => updateTab(d, tab.id, { name: 'Renamed' }))).toBe(true);
    expect(get(dirty)).toBe(true);
    undo();
    expect(get(dirty)).toBe(false);
    expect(await save()).toBe('saved');
    expect(puts).toEqual([]);

    // One change, saved: the body is the read less its own fields, with that change only, byte for byte.
    expect(apply('rename', (d) => updateTab(d, tab.id, { name: 'Renamed' }))).toBe(true);
    expect(await save()).toBe('saved');
    expect(puts.length).toBe(1);
    expect(puts[0].url).toContain(`/api/dashboards/${encodeURIComponent(d0.id)}`);
    const sent = JSON.parse(puts[0].body) as { format: number; revision: number; dashboard: unknown };
    expect(sent.format).toBe(READ_FORMAT);
    expect(sent.revision).toBe(d0.revision);
    const want = lessAnswerOnly(d0) as { tabs: Obj[] };
    want.tabs[0].name = 'Renamed';
    expect(JSON.stringify(sent.dashboard)).toBe(JSON.stringify(want));
  });
});
