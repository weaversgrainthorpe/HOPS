import { describe, it, expect, vi, afterEach } from 'vitest';
import { createDashboard, importConfig, mintHelperCode, saveDashboardAsNew, saveDashboard, uploadBackup } from './api';

// A refused change reaches the page through every way the page reads a refusal: fetchAPI, an upload (import, a backup
// file) and the HOPS helpers' calls. Each shows the server's words, never its code (R4). The refusal here is made up
// for the test (a 409 with words and a code, in error, message and detail alike, as the server sends a refusal), so
// that every path is shown to put the words on screen and never the code.
const WORDS = 'Nothing was changed: HOPS no longer makes this change this way. Reload the page, then try again.';
const BODY = { error: WORDS, message: WORDS, detail: WORDS, code: 'old_way', status: 409 };

function refuseEverything() {
  const answer = () => {
    const text = JSON.stringify(BODY);
    const r = {
      ok: false, status: 409, url: 'http://hops.example.com/api/x', headers: new Headers(),
      text: async () => text, json: async () => JSON.parse(text), blob: async () => new Blob([text]),
      clone: () => r
    };
    return r;
  };
  vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => answer()));
}

afterEach(() => vi.unstubAllGlobals());

describe('a refused change shows its words on every path', () => {
  const file = new File(['{}'], 'x.json', { type: 'application/json' });
  it.each([
    ['fetchAPI (create a dashboard)', () => createDashboard('N', '/n')],
    ['fetchAPI (a save)', () => saveDashboard('a', { id: 'a', name: 'a', path: '/a', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] }, 1)],
    ['fetchAPI (Save as a new dashboard)', () => saveDashboardAsNew({ id: 'a', name: 'a', path: '/a', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] })],
    ['an import', () => importConfig(file)],
    ['an upload of a backup file', () => uploadBackup(file)],
    ['the HOPS helpers\' calls', () => mintHelperCode()]
  ] as [string, () => Promise<unknown>][])('%s', async (_what, call) => {
    refuseEverything();
    const err = (await call().catch((e: unknown) => e)) as Error;
    expect(err).toBeInstanceOf(Error);
    expect(err.message).toContain(WORDS);
    expect(err.message).not.toContain('old_way');
  });
});
