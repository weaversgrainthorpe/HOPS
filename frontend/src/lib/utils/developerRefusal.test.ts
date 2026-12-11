// Task 72 fix round 1 (M-1): every reader of a failed answer turns HOPS's developer_refusal code into the one
// plain sentence; the developer's words go to the console (and HOPS logs them).
import { describe, it, expect, vi, afterEach } from 'vitest';
import { failedAnswerText, REFUSED_AS_INVALID, developerRefusalText } from './answerText';
import { uploadErrorMessage } from './uploadLimits';

const refusal = () => new Response(JSON.stringify({ error: 'Icon ID required', status: 400, code: 'developer_refusal' }), { status: 400 });

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('a developer refusal reads the same from every reader', () => {
  it('developerRefusalText: only the marked body', () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    expect(developerRefusalText({ error: 'x', code: 'developer_refusal' })).toBe(REFUSED_AS_INVALID);
    expect(developerRefusalText({ error: 'Choose a file first.' })).toBeNull();
    expect(developerRefusalText(null)).toBeNull();
  });
  it('failedAnswerText', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    expect(await failedAnswerText(refusal())).toBe(REFUSED_AS_INVALID);
    expect(warn).toHaveBeenCalledWith(expect.stringContaining('Icon ID required'));
  });
  it('uploadErrorMessage', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    expect(await uploadErrorMessage(refusal(), 'fallback')).toBe(REFUSED_AS_INVALID);
  });
  it('fetchAPI (any endpoint, not only the dashboard routes)', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    vi.stubGlobal('fetch', vi.fn(async () => refusal()));
    const api = await import('./api');
    const err = await api.getLatestScan().catch((e: Error) => e);
    expect((err as Error).message).toBe(REFUSED_AS_INVALID);
    expect(warn).toHaveBeenCalledWith(expect.stringContaining('Icon ID required'));
  });
});
