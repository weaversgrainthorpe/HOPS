// One layout version replaces the gridUnit marker. Every placement-carrying write says
// which layout version its placements are in; the server refuses a mismatch with a 409.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { saveDashboardV3, transferNodes, undoTransfer, getConfig, ConflictError } from './api';
import { layoutFormProblem, OLD_LAYOUT_FORM } from '$lib/stores/config';
import type { TreeDashboard } from '$lib/types/layout';
import { READ_FORMAT } from '$lib/generated/wire';
import { savedDashboard } from '$lib/utils/api';

function respond(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: status < 400, status, text: async () => JSON.stringify(body) }));
}
afterEach(() => vi.unstubAllGlobals());

const dash: TreeDashboard = { id: 'a', name: 'a', path: '/a', position: 0, revision: 3, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] };
const doc = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] };
const req = {
  mode: 'move' as const, sourceId: 'a', sourceRevision: 3, nodeIds: ['n'], targetId: 'b', targetRevision: 1,
  target: { tabId: 't' }
};
const bodyOf = () => JSON.parse((vi.mocked(fetch).mock.calls[0] as [string, RequestInit])[1].body as string);

describe('the save marker', () => {
  it('saveDashboardV3 sends the wire form\'s format number instead (data rework phase 3.2a; no gridUnit)', async () => {
    respond(200, { revision: 4, layout: doc });
    await saveDashboardV3('a', dash, 3);
    expect(bodyOf()).toEqual({ format: READ_FORMAT, dashboard: savedDashboard(dash as never), revision: 3 });
  });
  it('transferNodes and undoTransfer send the wire form\'s format number too (data rework phase 3.3; no layoutVersion, no gridUnit)', async () => {
    respond(200, { sourceRevision: 4, targetRevision: 2, layout: doc });
    await transferNodes(req);
    expect(bodyOf()).toEqual({ ...req, format: READ_FORMAT });
    vi.unstubAllGlobals();
    respond(200, { sourceRevision: 5, targetRevision: 3, layout: doc });
    const side = (id: string, revision: number) => ({ id, revision, dashboard: { ...dash, id } });
    await undoTransfer({ source: side('a', 4), target: side('b', 2), kind: 'tabs' });
    expect(bodyOf()).toEqual({ source: side('a', 4), target: side('b', 2), kind: 'tabs', format: READ_FORMAT });
  });
  it('a 409 layout_version_mismatch shows the server\'s reload message, never a revision conflict', async () => {
    const detail = 'HOPS was updated since this page was loaded, so this change was not saved; reload the page.';
    respond(409, { error: 'layout_version_mismatch', detail });
    const err = (await saveDashboardV3('a', dash, 3).catch((e: unknown) => e)) as Error;
    expect(err).not.toBeInstanceOf(ConflictError);
    expect(err.message).toBe(detail);
    respond(409, { error: 'layout_version_mismatch' });
    await expect(transferNodes(req)).rejects.toThrow(/reload the page/);
  });
});

describe('GET /api/config keeps the marker as sent', () => {
  it('the format marker is held as sent: this build\'s, or another', async () => {
    respond(200, doc);
    expect((await getConfig()).format).toBe(READ_FORMAT);
    respond(200, { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] });
    expect((await getConfig()).format).toBe(0);
  });
});

describe('layoutFormProblem', () => {
  it('is null only for an answer in the format this build reads', () => {
    expect(layoutFormProblem({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] })).toBeNull();
    expect(layoutFormProblem({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] })).toBe(OLD_LAYOUT_FORM);
    // An older format (0), a newer one (a server updated after this page loaded) and none at all are another form.
    expect(layoutFormProblem({ format: READ_FORMAT + 1, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] })).toBe(OLD_LAYOUT_FORM);
    expect(layoutFormProblem({ configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] } as never)).toBe(OLD_LAYOUT_FORM);
    expect(layoutFormProblem({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', gridUnit: 2, dashboards: [] } as never)).toBe(OLD_LAYOUT_FORM);
    expect(layoutFormProblem(null)).toBe(OLD_LAYOUT_FORM);
  });
  it('says what to do', () => {
    expect(OLD_LAYOUT_FORM).toMatch(/reload/i);
  });
});
