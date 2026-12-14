import { describe, it, expect, vi, afterEach } from 'vitest';
import { createDashboard, importConfig, mintHelperCode, saveDashboardAsNew, saveDashboardV3, uploadBackup } from './api';

// The look-only preview's refusal (data rework, batch 3; dev builds only) reaches the page through every way the
// page reads a refusal: fetchAPI, an upload (import, a backup file) and the HOPS helpers' calls (an export is made in
// the preview too, from the tables, since phase 3.9 b2). Each
// shows the server's words, never its code (R4). The server sends them in error, message and detail alike
// (backend/internal/api/dashboard_handlers.go, lookOnlyAnswer).
const WORDS = 'This preview is look-only: nothing was changed.';
const BODY = { error: WORDS, message: WORDS, detail: WORDS, code: 'look_only', status: 409 };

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

describe('the look-only refusal shows its words on every path', () => {
  const file = new File(['{}'], 'x.json', { type: 'application/json' });
  it.each([
    ['fetchAPI (create a dashboard)', () => createDashboard('N', '/n')],
    ['fetchAPI (a save)', () => saveDashboardV3('a', { id: 'a', name: 'a', path: '/a', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] }, 1)],
    ['fetchAPI (Save as a new dashboard)', () => saveDashboardAsNew({ id: 'a', name: 'a', path: '/a', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] })],
    ['an import', () => importConfig(file)],
    ['an upload of a backup file', () => uploadBackup(file)],
    ['the HOPS helpers\' calls', () => mintHelperCode()]
  ] as [string, () => Promise<unknown>][])('%s', async (_what, call) => {
    refuseEverything();
    const err = (await call().catch((e: unknown) => e)) as Error;
    expect(err).toBeInstanceOf(Error);
    expect(err.message).toContain(WORDS);
    expect(err.message).not.toContain('look_only');
  });
});
