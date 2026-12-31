import { describe, it, expect, vi, afterEach } from 'vitest';
import {
  saveDashboard, transferNodes, LIGHT_READ_TIMEOUT_MS, getConfig, getConfigFor, getDashboard, dismissNotice, downloadNoticeReport, createDashboard, reorderDashboards, addResults, ConflictError, MigrationFailedError
} from './api';
import type { TreeDashboard } from '#lib/types/layout.ts';
import { savedDashboard } from '#lib/utils/api.ts';
import { READ_FORMAT } from '#lib/generated/wire.ts';

function respond(status: number, body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn().mockResolvedValue({
      ok: status < 400,
      status,
      text: async () => JSON.stringify(body)
    })
  );
}

afterEach(() => vi.unstubAllGlobals());

const dash: TreeDashboard = { id: 'a', name: 'a', path: '/a', position: 0, revision: 3, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] };
const doc = { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] };

describe('fetchAPI error mapping', () => {
  it('maps 409 conflict to ConflictError', async () => {
    respond(409, { error: 'conflict', dashboardId: 'a', currentRevision: 9 });
    const err = await saveDashboard('a', dash, 3).catch((e: unknown) => e) as ConflictError;
    expect(err).toBeInstanceOf(ConflictError);
    expect(err.dashboardId).toBe('a');
    expect(err.currentRevision).toBe(9);
  });

  it('a 409 path_taken shows the server sentence', async () => {
    respond(409, { error: 'path_taken', detail: '/a is already the address of "a"; choose another.' });
    const err = await createDashboard('X', '/a').catch((e: unknown) => e) as Error;
    expect(err).not.toBeInstanceOf(ConflictError);
    expect(err.message).toBe('/a is already the address of "a"; choose another.');
  });

  // Fix round 25 (owner, 2026-12-08: "failure technical details should go"): the error carries the plain message, the
  // kind and the hint; technical words an older server sent are never read.
  it('maps 503 migration_failed to MigrationFailedError, with no technical words', async () => {
    respond(503, { error: 'migration_failed', detail: 'bad row', backupHint: 'x' });
    const err = await getConfig().catch((e: unknown) => e) as MigrationFailedError;
    expect(err).toBeInstanceOf(MigrationFailedError);
    expect([err.message, err.hint]).toEqual(["HOPS couldn't update your saved dashboards to this version", 'x']);
    expect(JSON.stringify({ ...err, message: err.message })).not.toContain('bad row');
  });

  // R2 "Who is told why" (owner, 2026-11-30): a visitor is sent only "unavailable"; the page then says only that.
  it('maps 503 unavailable to MigrationFailedError of kind unavailable, with no words', async () => {
    respond(503, { error: 'unavailable', status: 503 });
    const err = await getConfig().catch((e: unknown) => e) as MigrationFailedError;
    expect(err).toBeInstanceOf(MigrationFailedError);
    expect([err.kind, err.hint, err.report, err.message]).toEqual(['unavailable', '', false, "HOPS isn't available right now."]);
  });

  it('carries the upgrade\'s ask for a report', async () => {
    respond(503, { error: 'migration_failed', kind: 'upgrade', detail: 'row 7', backupHint: 'Please report the problem', report: true });
    const err = await getConfig().catch((e: unknown) => e) as MigrationFailedError;
    expect([err.kind, err.report]).toEqual(['upgrade', true]);
  });

  it('leaves other 503s as plain errors', async () => {
    respond(503, { error: 'Config unavailable' });
    const err = await getConfig().catch((e: unknown) => e) as Error;
    expect(err).not.toBeInstanceOf(MigrationFailedError);
    expect(err.message).toBe('Config unavailable');
  });
});

describe('GET /api/config', () => {
  // Review 3.6c list r4, R4-1: the banner about HOPS 2's mixed-up ids is gone; an older server's list is not kept.
  it('returns the v3 document, without an older server\'s list of renamed ids', async () => {
    respond(200, { ...doc, migrationNotices: ['n'] });
    expect(await getConfig()).toEqual(doc);
  });

  it('returns the server notices; a malformed notice is dropped visibly, never failing the load', async () => {
    respond(200, { ...doc, notices: [{ id: 'n1', text: 'Hello' }] });
    expect(await getConfig()).toEqual({ ...doc, notices: [{ id: 'n1', text: 'Hello' }] });
    // A malformed entry is dropped and COUNTED (the banner says so); the dashboards still load.
    respond(200, { ...doc, notices: [{ id: 'n1' }, { id: 'n2', text: 'Ok' }, 'x'] });
    expect(await getConfig()).toEqual({ ...doc, notices: [{ id: 'n2', text: 'Ok' }], noticesUnreadable: 2 });
    respond(200, { ...doc, notices: 'nope' });
    expect(await getConfig()).toEqual({ ...doc, notices: [], noticesUnreadable: 1 });
  });

  // A line's list keeps only the reader's sentence (owner, 2026-12-08: "lets drop the technical details - they add no
  // value to admin"): a field the page doesn't show (here a detail) is not kept; the notice's own Details are.
  it('keeps a notice\'s list, with no Details on the notice (fix round 25) or a line (fix round 22); a line it can\'t read is counted, never dropped silently', async () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => {});
    respond(200, { ...doc, notices: [{ id: 'stored-1', text: 'Changed.', detail: 'why', lines: [
      { text: 'One.', detail: 'd1' }, { text: 'Two.', at: '2026-12-06T10:00:00Z', atText: '10:00' }, { detail: 'no text' }, 5] }] });
    expect(await getConfig()).toEqual({ ...doc, notices: [{ id: 'stored-1', text: 'Changed.', lines: [
      { text: 'One.' }, { text: 'Two.', at: '2026-12-06T10:00:00Z', atText: '10:00' }], linesUnreadable: 2 }] });
    // Written to the console as well, as an unreadable notice is (review B5).
    expect(err).toHaveBeenCalledWith(expect.stringContaining(': unreadable notice lines'), [{ detail: 'no text' }, 5]);
    err.mockRestore();
  });

  // R3.6c list fix round 1: a line's group (its small heading in the upgrade's list) and the backup time it names. A
  // group this page doesn't know (a page from another version, which VersionMismatchBanner says) is no group: the
  // banner still shows the line, under "You may want to look at".
  it('keeps a line\'s group and the backup time it names; a group it doesn\'t know is none, the line kept', async () => {
    respond(200, { ...doc, notices: [{ id: 'stored-2', text: 'Changed.', lines: [
      { text: 'A.', group: 'look-at' }, { text: 'B {backup made}.', group: 'nothing-to-do', backupAt: '2026-12-04T08:00:02Z', backupAtText: '{backup made}' },
      { text: 'C.', group: 'sideways' }] }] });
    expect(await getConfig()).toEqual({ ...doc, notices: [{ id: 'stored-2', text: 'Changed.', lines: [
      { text: 'A.', group: 'look-at' }, { text: 'B {backup made}.', group: 'nothing-to-do', backupAt: '2026-12-04T08:00:02Z', backupAtText: '{backup made}' },
      { text: 'C.' }] }] });
  });

  // Round 29: an upgrade's or a restore's one report. Fix round 30 (R29-8): its file's name is in its words and in the
  // Download's own name, so a reportFile field (an older server's) is never kept.
  it('keeps that a notice is a report, and no file name field', async () => {
    respond(200, { ...doc, notices: [{ id: 'stored-3', text: 'Upgraded.', report: true, reportFile: 'hops-upgrade-report-2026-12-08-175302.txt' },
      { id: 'stored-4', text: 'Odd.', report: 'yes', reportFile: 7 }] });
    expect(await getConfig()).toEqual({ ...doc, notices: [
      { id: 'stored-3', text: 'Upgraded.', report: true },
      { id: 'stored-4', text: 'Odd.' }] });
  });

  // Task 195: that a notice tells of removed pictures is kept (the sign-in message is told by it); anything else in
  // that field is not. A notice's kind is the server's: the page reads nothing by it, so it doesn't keep it.
  it('keeps that a notice tells of removed pictures, and not its kind', async () => {
    respond(200, { ...doc, notices: [{ id: 'stored-5', kind: 'import-pictures-removed', text: 'Removed.', picturesRemoved: true },
      { id: 'stored-6', kind: 7, text: 'Odd.', picturesRemoved: 'yes' }] });
    expect(await getConfig()).toEqual({ ...doc, notices: [
      { id: 'stored-5', text: 'Removed.', picturesRemoved: true },
      { id: 'stored-6', text: 'Odd.' }] });
  });

  // Round 29: a report's Download, named as the server names its file.
  it('downloads a report with the name the server gives it', async () => {
    const blob = new Blob(['the report']);
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, blob: async () => blob,
      headers: new Headers({ 'Content-Disposition': 'attachment; filename="hops-restore-report-2026-12-08-101500.txt"' }) });
    vi.stubGlobal('fetch', fetchMock);
    expect(await downloadNoticeReport('stored-3')).toEqual({ blob, name: 'hops-restore-report-2026-12-08-101500.txt' });
    expect(fetchMock.mock.calls[0][0]).toMatch(/\/notices\/stored-3\/report$/);
  });

  it('a report the server no longer has fails with its words', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 404, headers: new Headers(),
      text: async () => JSON.stringify({ error: "That's no longer on HOPS. Reload the page." }) }));
    await expect(downloadNoticeReport('stored-3')).rejects.toThrow("That's no longer on HOPS. Reload the page.");
  });

  it('keeps a failed restore\'s backup moment and a notice\'s several links (review S4; Task 156)', async () => {
    const links = [{ href: '/settings/backgrounds', label: 'Settings › Backgrounds' }, { href: '/settings/icons', label: 'Settings › Icons' }];
    respond(200, { ...doc, notices: [
      { id: 'stored-2', text: 'x', at: '2026-12-05T09:00:01Z', atText: 'a', backupAt: '2026-12-04T08:00:02Z', backupAtText: 'b' },
      { id: 'pictures', text: 'y', link: links[0], links: [...links, { href: 4 }] },
      { id: 'bad', text: 'z', backupAt: 5, backupAtText: 'b' }
    ] });
    expect(await getConfig()).toEqual({ ...doc, notices: [
      { id: 'stored-2', text: 'x', at: '2026-12-05T09:00:01Z', atText: 'a', backupAt: '2026-12-04T08:00:02Z', backupAtText: 'b' },
      { id: 'pictures', text: 'y', link: links[0], links },
      { id: 'bad', text: 'z' }
    ] });
  });

  it('keeps a notice\'s link (the settings page to act from) and its moment; malformed ones are dropped', async () => {
    const link = { href: '/settings/global#status-checks', label: 'Status check settings' };
    respond(200, { ...doc, notices: [
      { id: 'status-checks-behind', text: 'Slow', link },
      { id: 'status-save-failed', text: 'since 14:02', at: '2026-11-18T14:02:00Z', atText: '14:02' },
      { id: 'bad', text: 't', link: { href: 3 }, at: 4 }
    ] });
    expect(await getConfig()).toEqual({ ...doc, notices: [
      { id: 'status-checks-behind', text: 'Slow', link },
      { id: 'status-save-failed', text: 'since 14:02', at: '2026-11-18T14:02:00Z', atText: '14:02' },
      { id: 'bad', text: 't' }
    ] });
  });

  it('takes the Date and time style; one this page doesn\'t know is never used', async () => {
    respond(200, { ...doc, dateStyle: 'us' });
    expect(await getConfig()).toEqual({ ...doc, dateStyle: 'us' });
    const err = vi.spyOn(console, 'error').mockImplementation(() => {});
    respond(200, { ...doc, dateStyle: 'klingon' });
    // Held as sent (the answer's own), and said; the page's style falls back to the default (dateStyleValue).
    expect(await getConfig()).toEqual({ ...doc, dateStyle: 'klingon' });
    expect(err).toHaveBeenCalled();
    err.mockRestore();
    respond(200, { ...doc });
    expect(await getConfig()).toEqual({ ...doc });
  });

  it('passes on partyCycle only when HOPS sends exactly true (the owner\'s internal builds)', async () => {
    respond(200, { ...doc, partyCycle: true });
    expect(await getConfig()).toEqual({ ...doc, partyCycle: true });
    respond(200, { ...doc, partyCycle: 'yes' });
    expect(await getConfig()).toEqual({ ...doc });
  });

  it('keeps a notice\'s warning level and stickiness (backup problems); unknown values are dropped', async () => {
    respond(200, { ...doc, notices: [{ id: 'backup-x', text: 'Backup failed', level: 'warning', sticky: true }, { id: 'n', text: 't', level: 'loud', sticky: 'yes' }] });
    expect(await getConfig()).toEqual({ ...doc, notices: [{ id: 'backup-x', text: 'Backup failed', level: 'warning', sticky: true }, { id: 'n', text: 't' }] });
  });

  it('keeps the format marker as sent so the editor can tell the form', async () => {
    respond(200, { ...doc, format: 7 });
    expect((await getConfig()).format).toBe(7);
    respond(200, doc);
    expect((await getConfig()).format).toBe(0);
  });

  it('dismissNotice POSTs to /api/notices/{id}/dismiss (id encoded)', async () => {
    respond(204, null);
    await dismissNotice('a/b');
    const [url, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/api/notices/a%2Fb/dismiss');
    expect(init.method).toBe('POST');
  });

  it('anything with no format marker or no dashboards list is a visible error, never an empty dashboard list', async () => {
    for (const body of [{ dashboards: [dash] }, { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC' }, { schemaVersion: 2, dashboards: [] }, null]) {
      respond(200, body);
      await expect(getConfig()).rejects.toThrow(/can't read/);
    }
  });
});

describe('every placement-carrying write says which layout version it is in', () => {
  const req = {
    mode: 'move' as const, sourceId: 'a', sourceRevision: 3, nodeIds: ['n'], targetId: 'b', targetRevision: 1,
    target: { tabId: 't' }
  };
  it('transferNodes POSTs the wire form\'s format with the request', async () => {
    respond(200, { sourceRevision: 4, targetRevision: 2, layout: doc });
    await transferNodes(req);
    const [url, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(url).toContain('/dashboards/transfer');
    expect(JSON.parse(init.body as string)).toEqual({ ...req, format: READ_FORMAT });
  });
  it('a 409 page_out_of_date surfaces the server\'s reload message (and is not a revision conflict)', async () => {
    const detail = 'HOPS was upgraded since this page was loaded, so this change was not saved; reload the page.';
    respond(409, { error: 'page_out_of_date', detail });
    const err = await saveDashboard('a', dash, 3).catch((e: unknown) => e) as Error;
    expect(err).not.toBeInstanceOf(ConflictError);
    expect(err.message).toBe(detail);
    respond(409, { error: 'page_out_of_date', detail });
    await expect(transferNodes(req)).rejects.toThrow(detail);
  });
  it('a 409 page_out_of_date without a detail still says to reload', async () => {
    respond(409, { error: 'page_out_of_date' });
    await expect(saveDashboard('a', dash, 3)).rejects.toThrow(/HOPS was upgraded.*; reload the page/);
  });
});

describe('dashboard writes', () => {
  it('saveDashboard PUTs {format, dashboard, revision} in the wire form and returns the revision and fresh document', async () => {
    respond(200, { revision: 4, layout: doc });
    const r = await saveDashboard('a', dash, 3);
    expect(r).toEqual({ revision: 4, layout: doc });
    const [url, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(url).toContain('/dashboards/a');
    expect(init.method).toBe('PUT');
    expect(JSON.parse(init.body as string)).toEqual({ format: READ_FORMAT, dashboard: savedDashboard(dash as any), revision: 3 });
  });

  it("saveDashboard from the Edit dashboard dialog says so, so a refusal points at that dialog's own fields", async () => {
    respond(200, { revision: 4, layout: doc });
    await saveDashboard('a', dash, 3, { from: 'edit-dashboard-dialog' });
    const [, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(JSON.parse(init.body as string)).toEqual({ format: READ_FORMAT, dashboard: savedDashboard(dash as any), revision: 3, from: 'edit-dashboard-dialog' });
  });

  it('saveDashboard sends the dashboard\'s own settings inside it, and says what the save left out', async () => {
    respond(200, { revision: 4, warning: 'Saved. HOPS left out settings that other choices hide, so they no longer apply: x.' });
    // The header and the background go as they are held (phase 3.2b step 13: no inherit form); what the save left
    // out is HOPS's own words, passed on as they are.
    const withHeader = { ...dash, header: { left: 'none', leftText: 'Hi' }, background: { kind: 'picture', picture: 'preset:a.jpg' },
      settings: { statusCheckIntervalMinutes: 5 } } as typeof dash;
    const r = await saveDashboard('a', withHeader, 3);
    const [, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(JSON.parse(init.body as string).dashboard.settings).toEqual({ statusCheckIntervalMinutes: 5 });
    expect(JSON.parse(init.body as string).dashboard.header).toEqual({ left: 'none', leftText: 'Hi' });
    expect(JSON.parse(init.body as string).dashboard.background).toEqual({ kind: 'picture', picture: 'preset:a.jpg' });
    expect(r.warning).toBe('Saved. HOPS left out settings that other choices hide, so they no longer apply: x.');
    respond(200, { revision: 5, warning: 'HOPS made no backup before this change.' });
    const r2 = await saveDashboard('a', withHeader, 4);
    expect(r2.warning).toBe('HOPS made no backup before this change.');
  });

  it('a fresh answer in the wire form is held as sent', async () => {
    respond(200, { status: 'ok', layout: { format: READ_FORMAT, dashboards: [] } });
    expect(await reorderDashboards(['b', 'a'])).toEqual({ layout: { format: READ_FORMAT, dashboards: [] } });
  });

  it('createDashboard POSTs {name, path} and needs the new id back', async () => {
    respond(200, { id: 'n1', revision: 1, layout: doc });
    expect(await createDashboard('N', '/n')).toEqual({ id: 'n1', revision: 1, layout: doc });
    const [url, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/dashboards$/);
    expect(init.method).toBe('POST');
    expect(JSON.parse(init.body as string)).toEqual({ name: 'N', path: '/n' });
    respond(200, { status: 'ok' });
    await expect(createDashboard('N', '/n')).rejects.toThrow(/^HOPS may have made the dashboard/);
  });

  it('reorderDashboards PUTs {order}', async () => {
    respond(200, { status: 'ok', layout: doc, warning: 'Pre-update backup failed' });
    expect(await reorderDashboards(['b', 'a'])).toEqual({ layout: doc, warning: 'Pre-update backup failed' });
    const [url, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(url).toContain('/dashboards/order');
    expect(init.method).toBe('PUT');
    expect(JSON.parse(init.body as string)).toEqual({ order: ['b', 'a'] });
  });

  it('addResults sends the folder target and returns the warning', async () => {
    respond(200, { promoted: 2, dashboardPath: '/a', warning: 'Folder "X" may need resizing to show all its tiles.', layout: doc });
    const r = await addResults({ dashboardId: 'a', tabId: 't', folderId: 'f' }, [1, 2]);
    expect(r).toEqual({ promoted: 2, dashboardPath: '/a', warning: 'Folder "X" may need resizing to show all its tiles.', layout: doc });
    const [, init] = vi.mocked(fetch).mock.calls[0] as [string, RequestInit];
    expect(JSON.parse(init.body as string)).toEqual({ target: { dashboardId: 'a', tabId: 't', folderId: 'f' }, ids: [1, 2] });
  });
});

describe('index-plus-one and one-dashboard reads', () => {
  const ok = (body: unknown) => vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 200 })));
  const whole = { id: 'a', name: 'A', path: '/a', position: 0, adminOnly: false, revision: 1, tabs: [] };
  const entry = { id: 'b', name: 'B', path: '/b', position: 0, adminOnly: false, revision: 2, partial: true };

  it('getConfigFor asks for the dashboard (encoded) and returns the document and its revision', async () => {
    ok({ format: 0, signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [whole, entry], configRevision: 'abc' });
    const got = await getConfigFor('my dash');
    expect(vi.mocked(fetch).mock.calls[0][0]).toContain('/config?dashboard=my%20dash');
    expect(got.configRevision).toBe('abc');
    expect(got.config.dashboards).toHaveLength(2);
    ok({ format: 0, signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [entry], configRevision: 'abc', missing: 'nope' });
    expect((await getConfigFor('nope')).missing).toBe('nope');
  });
  it('getConfigFor: index entries without a revision, or a dashboard with neither tabs nor the mark, are a visible error', async () => {
    ok({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [whole, entry] });
    await expect(getConfigFor('a')).rejects.toThrow(/can't read/);
    ok({ format: 0, signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'c', name: 'C', path: '/c', position: 0, adminOnly: false, revision: 1 }], configRevision: 'abc' });
    await expect(getConfigFor('c')).rejects.toThrow(/can't read/);
  });
  it('getConfigFor accepts the whole config (the offline copy): nothing partial, no revision', async () => {
    ok({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [whole] });
    expect((await getConfigFor('a')).configRevision).toBe('');
  });
  it('getConfig refuses a document holding index entries', async () => {
    ok({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [whole, entry] });
    await expect(getConfig()).rejects.toThrow(/can't read/);
  });
  it('getDashboard refuses another dashboard or one without content', async () => {
    ok({ dashboard: whole, revision: 1, configRevision: 'abc' });
    expect((await getDashboard('a')).revision).toBe(1);
    await expect(getDashboard('z')).rejects.toThrow(/can't read/);
    ok({ dashboard: entry, revision: 2, configRevision: 'abc' });
    await expect(getDashboard('b')).rejects.toThrow(/can't read/);
  });
  it('saveDashboard refuses an index entry or a dashboard without tabs, before any request', async () => {
    ok({ revision: 2 });
    await expect(saveDashboard('b', entry as never, 2)).rejects.toThrow(/not the whole dashboard/);
    await expect(saveDashboard('c', { id: 'c', name: 'C', path: '/c', position: 0, adminOnly: false, revision: 1 } as never, 1)).rejects.toThrow(/not the whole dashboard/);
    await expect(saveDashboard('p', { ...whole, partial: true } as never, 1)).rejects.toThrow(/not the whole dashboard/);
    expect(fetch).not.toHaveBeenCalled();
    expect((await saveDashboard('a', whole as never, 1)).revision).toBe(2);
  });
  it('saveDashboard refuses a dashboard of the signed-out view, before any request', async () => {
    ok({ revision: 2 });
    await expect(saveDashboard('a', { ...whole, signedOutView: true } as never, 1)).rejects.toThrow(/signed-out view/);
    expect(fetch).not.toHaveBeenCalled();
  });
  it('the config reads pass the signed-out view mark on', async () => {
    ok({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [whole], signedOutView: true });
    expect((await getConfig()).signedOutView).toBe(true);
    ok({ dashboard: whole, revision: 1, configRevision: 'abc', signedOutView: true });
    expect((await getDashboard('a')).signedOutView).toBe(true);
  });
  it('getConfig with a timeout ends in a plain failure when the server never answers', async () => {
    vi.stubGlobal('fetch', vi.fn((_u: string, o: RequestInit) => new Promise((_res, rej) => {
      o.signal?.addEventListener('abort', () => rej(o.signal?.reason));
    })));
    // Browsers without AbortSignal.timeout (older iPads, kiosk WebViews) too.
    const native = AbortSignal.timeout;
    (AbortSignal as unknown as { timeout?: unknown }).timeout = undefined;
    try {
      await expect(getConfig({ timeoutMs: 5 })).rejects.toThrow(/took too long/);
    } finally {
      AbortSignal.timeout = native;
    }
  });
  it('the light reads are bounded: a server that never answers ends in a plain failure, and the timer is cleared on an answer', async () => {
    vi.useFakeTimers();
    try {
      vi.stubGlobal('fetch', vi.fn((_u: string, o: RequestInit) => new Promise((_res, rej) => {
        o.signal?.addEventListener('abort', () => rej(o.signal?.reason));
      })));
      for (const read of [() => getDashboard('a'), () => getConfigFor('a')]) {
        const failed = expect(read()).rejects.toThrow(/took too long/);
        await vi.advanceTimersByTimeAsync(LIGHT_READ_TIMEOUT_MS);
        await failed;
      }
      vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] }), { status: 200 })));
      await getConfigFor('a');
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });
  it('getConfig clears its timer once answered, and a failure that is not the timeout stays itself', async () => {
    vi.useFakeTimers();
    try {
      vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] }), { status: 200 })));
      await getConfig({ timeoutMs: 60_000 });
      expect(vi.getTimerCount()).toBe(0);
      vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
      await expect(getConfig({ timeoutMs: 60_000 })).rejects.toThrow("HOPS couldn't be reached. Check that it's running and your network is up, then try again.");
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });
});

// Task 30 (audit 9.14): a dashboard route's developer refusal reaches the user as a plain sentence.
describe('developer refusals from the dashboard routes', () => {
  it('a 400 naming the request shape is shown plainly, the raw words only in the console', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'nodeIds must list at least one item', code: 'developer_refusal' }), { status: 400 })));
    const api = await import('./api');
    const err = await api.transferNodes({ sourceId: 'a', targetId: 'b', nodeIds: [], target: { tabId: 't' } } as never).catch((e: Error) => e);
    expect((err as Error).message).toBe(api.REFUSED_AS_INVALID);
    expect(warn).toHaveBeenCalledWith(expect.stringContaining('nodeIds must list at least one item'));
    warn.mockRestore();
    vi.unstubAllGlobals();
  });
  // Task 9.44: HOPS's mark on the answer decides, never words found in it: a name can hold any of them.
  it('a refusal the person can put right is shown whole, whatever is in the name it quotes', async () => {
    const words = 'Not saved: every name like "nodeIds" is taken. Rename some of those dashboards, then try again.';
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: words }), { status: 400 })));
    const api = await import('./api');
    await expect(api.duplicateDashboard('a')).rejects.toThrow(words);
    vi.unstubAllGlobals();
  });
});
