import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import * as api from './api';
import { ANSWER_UNREADABLE, errorReasonShort } from './errors';
import type { TreeDashboard } from '#lib/types/layout.ts';

// Task 9.30, A30-3: a 200 that isn't HOPS's answer (a reverse proxy whose own sign-in ended answers HOPS's calls with
// its sign-in page). It was read as an empty answer, so a password change, a delete or a pin HOPS never saw was reported
// as done. An empty body and a 204 are still an answer with nothing in it.
const caught = (p: Promise<unknown>) => p.then(() => { throw new Error('it was taken as done'); }, (e: unknown) => e as Error);
const answer = (body: string | null, status = 200) => vi.stubGlobal('fetch', vi.fn(async () => new Response(body, { status })));
const proxyPage = () => answer('<!doctype html><title>Sign in to the proxy</title>');
const dash = (id: string) => ({ id, name: id, path: `/${id}`, position: 0, adminOnly: false, revision: 3, tabs: [] }) as unknown as TreeDashboard;

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => {}));
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

// The calls whose answer says nothing the page needs: done, unless the call throws.
const DONE_IF_ANSWERED: [string, () => Promise<unknown>][] = [
  ['Change password', () => api.changePassword('old', 'new')],
  ['Sign out', () => api.logout()],
  ['Dismiss a notice', () => api.dismissNotice('n')],
  ['Delete a dashboard', () => api.deleteDashboard('d', 1)],
  ['Delete several dashboards', () => api.deleteDashboards([{ id: 'd', revision: 1 }])],
  ['Factory reset', () => api.resetConfig()],
  ["An icon's Edit…", () => api.editPicture('icon', 'yours:1', { name: 'A', category: 'uploads' })],
  ["A category's Edit…", () => api.editPictureCategory('icon', 'yours:1', { name: 'A' })],
  ["A Discovery category's Edit…", () => api.updateDiscoveryCategory('yours:1', { name: 'A' })],
  ['Delete a backup', () => api.deleteBackup('b')],
  ['Pin a backup', () => api.pinBackup('b', true)],
  ['Delete a damaged copy', () => api.deleteDamagedCopy('c')],
  ['Delete a leftover backup file', () => api.deleteBackupLeftover({ name: 'x' } as Parameters<typeof api.deleteBackupLeftover>[0])],
  ['Delete an old file', () => api.deleteOldFile({ path: 'x' } as Parameters<typeof api.deleteOldFile>[0])],
  ['Discard a waiting restore', () => api.discardPendingRestore()],
  ['Delete a Removed pictures list', () => api.deleteRemovedPictures(1)]
];

describe("a 200 that isn't HOPS's answer", () => {
  it.each(DONE_IF_ANSWERED)('%s: never taken as done', async (_what, call) => {
    proxyPage();
    const e = await caught(call());
    expect(e.message).toBe(ANSWER_UNREADABLE);
    expect(api.outcomeUnknown(e)).toBe(true);
  });

  it.each(DONE_IF_ANSWERED)('%s: an empty answer and a 204 are still done', async (_what, call) => {
    answer('');
    await call();
    answer(null, 204);
    await call();
  });

  it.each<[string, () => Promise<unknown>]>([
    ['the settings', () => api.listSettings()],
    ['Create backup', () => api.createBackup()],
    ['Save a setting', () => api.updateSetting('status_check_interval', 5)],
    ['the dead links', () => api.getDeadLinks()],
    ['an address looked up', () => api.lookupAddress('http://nas.example.lan')],
    ['the detectors', () => api.listDetectors()],
    ["the tiles' status", () => api.getStatuses(['a'])],
    ['Removed pictures', () => api.getRemovedPictures()],
    ['Add category', () => api.addPictureCategory('icon', { name: 'A' })]
  ])('%s: said, never nothing handed to the page', async (_what, call) => {
    proxyPage();
    expect((await caught(call())).message).toBe(ANSWER_UNREADABLE);
  });

  // A30-10: an answer of HOPS's own kind but not the one asked for (an empty one, or without what the page needs) was said
  // 5 other ways, some of them as if HOPS couldn't read its own answer, none with what to do next.
  it.each<[string, () => Promise<unknown>]>([
    ['the icons or backgrounds', () => api.getPictureList('icon')],
    ['what uses them', () => api.getPictureUsage('icon')],
    ['their categories', () => api.getPictureCategories('icon')],
    ["Discovery's categories", () => api.getDiscoveryCategories()],
    ['the HOPS helpers, a page that is not HOPS', () => { proxyPage(); return api.getHelperComputers(); }],
    ["the helpers' address", () => api.setHelperAddress('http://nas.example.lan')],
    ['a pairing code', () => api.mintHelperCode()],
    ["a computer's actions", () => api.getHelperActions('h1')],
    ['Check all links now', () => api.startLinkCheck()],
    ['the last link check', () => api.getLastLinkCheck()],
    ['whether a site opens Inside HOPS', () => api.checkFrame('http://nas.example.lan')]
  ])("%s: an answer without what was asked for is said the one way", async (_what, call) => {
    answer('{}');
    expect((await caught(call())).message).toBe(ANSWER_UNREADABLE);
  });

  // A write that must not be tried again blindly (a second copy, tiles added twice) keeps saying to check first.
  it.each<[string, () => Promise<unknown>, string]>([
    ['Duplicate', () => api.duplicateDashboard('d'), "HOPS didn't confirm the copy. Reload the page to check it's there."],
    ['Save as a new dashboard', () => api.saveDashboardAsNew(dash('d')), "HOPS didn't confirm the save. Reload the page to check your change is there."],
    ['Move to another dashboard', () => api.transferNodes({ mode: 'move', sourceId: 'a', sourceRevision: 1, nodeIds: ['n'], targetId: 'b', targetRevision: 1, target: { tabId: 't' } }), "HOPS didn't confirm the save. Reload the page to check your change is there."],
    ['its Undo', () => api.undoTransfer({ source: { id: 'a', revision: 1, dashboard: dash('a') }, target: { id: 'b', revision: 1, dashboard: dash('b') } }), "HOPS didn't confirm the save. Reload the page to check your change is there."],
    ['Add from Discovery', () => api.addResults({ dashboardId: 'd' }, [1]), "HOPS didn't confirm that the tiles were added. Reload the page to check."],
    ['Delete leftover pictures', () => api.deleteLeftoverPictures([]), "HOPS didn't say which leftover pictures it deleted. Reload the page to check."],
    ['Clean up now', () => api.confirmBackupCleanup(['b']), "HOPS didn't confirm what was deleted. Reload the page to check."],
    ['Check database', () => api.startDatabaseCheck(), "HOPS didn't say whether the check started. Reload the page."]
  ])('%s: says to check, never to try again', async (_what, call, words) => {
    proxyPage();
    const e = await caught(call());
    expect(e.message).toBe(words);
    expect(api.outcomeUnknown(e)).toBe(true);
  });

  it('a file check may have started, and where to look', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(String(url).includes('/discovery/scan/file') ? '<html></html>' : '{}')));
    expect((await caught(api.uploadFileCheck('nas.lan'))).message).toBe(api.FILE_CHECK_OUTCOME_UNKNOWN);
  });

  it('in brackets, or in a message that says what to do itself, it is the clause alone', () => {
    expect(errorReasonShort(new Error(ANSWER_UNREADABLE))).toBe("HOPS sent an answer this page can't read");
    expect(errorReasonShort(ANSWER_UNREADABLE)).toBe("HOPS sent an answer this page can't read");
  });
});

// Task 9.28, R30-3: the same sign-in page in a download's place was saved as the file, and said as done.
describe("a web page in a download's place", () => {
  const FILES: [string, () => Promise<unknown>][] = [
    ['Export', () => api.exportConfig('all-dashboards')],
    ["A report's Download", () => api.downloadNoticeReport('n')],
    ["A damaged copy's Download", () => api.downloadDamagedCopy('c', false)],
    ["A leftover backup file's Download", () => api.downloadBackupLeftover('x')],
    ["An old file's Download", () => api.downloadOldFile({ path: 'x' } as Parameters<typeof api.downloadOldFile>[0])]
  ];
  const typed = (type: string) => vi.stubGlobal('fetch', vi.fn(async () => new Response('x', { headers: { 'Content-Type': type } })));

  it.each(FILES)('%s: said, and no file handed over to save', async (_what, call) => {
    for (const type of ['text/html; charset=utf-8', 'Text/HTML']) {
      typed(type);
      expect((await caught(call())).message).toBe(ANSWER_UNREADABLE);
    }
  });

  it.each(FILES)("%s: HOPS's own files are still handed over", async (_what, call) => {
    for (const type of ['application/octet-stream', 'application/zip', 'text/plain; charset=utf-8']) {
      typed(type);
      await expect(call()).resolves.toBeTruthy();
    }
  });
});
