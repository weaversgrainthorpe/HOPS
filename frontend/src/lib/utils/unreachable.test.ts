// A request that never got an answer from HOPS says so in HOPS's words, never in the browser's ("Failed to fetch"),
// and stays apart from "answered, but failed", "cut off part way" and "cancelled" (R2, R4, R29).
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import { getConfig, downloadNoticeReport, exportConfig, getHeldPageIcon, uploadPicture, uploadFileCheck, outcomeUnknown, httpStatusOf, getHelperComputers, FILE_CHECK_OUTCOME_UNKNOWN, login } from './api';
import { ANSWER_CUT_OFF, HOPS_UNREACHABLE, HopsUnreachableError, UNREACHABLE_SHORT, UPLOAD_CUT_OFF, errorReason, errorReasonInline, errorReasonShort, notSaved } from './errors';
import { isServerDown } from '#lib/stores/backendStatus.ts';
import { sendUpload } from './uploadLimits';

const caught = (p: Promise<unknown>) => p.then(() => { throw new Error('it worked'); }, (e: unknown) => e as Error);
const noAnswer = () => vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => {}));
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

describe('no answer from HOPS', () => {
  it('is said as what it is and what to do, whichever call it was; the browser\'s words go to the console', async () => {
    noAnswer();
    for (const call of [() => getConfig(), () => downloadNoticeReport('n1'), () => exportConfig('all-dashboards'), () => getHeldPageIcon(1), () => getHelperComputers()]) {
      const e = await caught(call());
      expect(e).toBeInstanceOf(HopsUnreachableError);
      expect(e.message).toBe(HOPS_UNREACHABLE);
      expect(isServerDown(e)).toBe(true);
      expect(httpStatusOf(e)).toBeUndefined();
      expect(outcomeUnknown(e)).toBe(true);
    }
    expect(JSON.stringify(vi.mocked(console.warn).mock.calls.map((c) => String(c[0]) + String(c[1])))).toContain('Failed to fetch');
  });

  it('a proxy that says HOPS is down says the same, and still carries its status', async () => {
    for (const status of [502, 503, 504]) {
      vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>Bad gateway</html>', { status })));
      for (const call of [() => getConfig(), () => exportConfig('all-dashboards'), () => getHelperComputers()]) {
        const e = await caught(call());
        expect(e.message).toBe(HOPS_UNREACHABLE);
        expect(isServerDown(e)).toBe(true);
      }
      expect(httpStatusOf(await caught(getConfig()))).toBe(status);
    }
  });

  it('HOPS answering that it failed is not "can\'t be reached"', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'HOPS is busy.' }), { status: 503 })));
    const own = await caught(getConfig());
    expect([own.message, isServerDown(own)]).toEqual(['HOPS is busy.', false]);
    vi.stubGlobal('fetch', vi.fn(async () => new Response('', { status: 500 })));
    const bare = await caught(getConfig());
    expect(bare.message).toMatch(/^HOPS hit a problem\./);
    expect(isServerDown(bare)).toBe(false);
  });

  it('an answer cut off part way is said as that, never as an empty answer or as unreachable', async () => {
    const cut = () => new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('{"a":')); c.error(new TypeError('network error')); } }), { status: 200 });
    vi.stubGlobal('fetch', vi.fn(async () => cut()));
    for (const call of [() => getConfig(), () => downloadNoticeReport('n1'), () => getHelperComputers()]) {
      const e = await caught(call());
      expect(e.message).toBe(ANSWER_CUT_OFF);
      expect(e).not.toBeInstanceOf(HopsUnreachableError);
      expect(outcomeUnknown(e)).toBe(true);
    }
  });

  it('a cancelled request stays a cancelled request', async () => {
    const ac = new AbortController();
    ac.abort();
    vi.stubGlobal('fetch', vi.fn(async (_u: string, o: RequestInit) => { throw o.signal!.reason; }));
    const e = await caught(sendUpload('/x', { signal: ac.signal }));
    expect(e.name).toBe('AbortError');
    const own = new AbortController();
    own.abort(new Error('This took too long'));
    expect((await caught(sendUpload('/x', { signal: own.signal }))).message).toBe('This took too long');
  });

  it('an upload with no answer names both causes, and keeps what depends on it', async () => {
    noAnswer();
    const file = new File(['x'], 'a.png');
    const e = await caught(uploadPicture('icon', file));
    expect(e.message).toBe(UPLOAD_CUT_OFF);
    expect(e.message).not.toContain('Failed to fetch');
    expect(e.message).toMatch(/HOPS couldn't be reached.*try again.*upload limit \(Settings › Global settings › Uploads\)/);
    expect(isServerDown(e)).toBe(false);
    expect((await caught(uploadFileCheck('192.168.1.5'))).message).toBe(FILE_CHECK_OUTCOME_UNKNOWN);
  });

  it('signing in says it in the same words', async () => {
    noAnswer();
    expect((await caught(login('x'))).message).toBe(HOPS_UNREACHABLE);
  });
});

describe('the sentence it lands in', () => {
  const e = new HopsUnreachableError();
  it('reads right once, before a full stop, in brackets, and as a refused save', () => {
    expect(notSaved(errorReason(e))).toBe(`Not saved: ${HOPS_UNREACHABLE}`);
    expect(`Couldn't load the settings: ${errorReasonInline(e)}.`).toBe(`Couldn't load the settings: ${HOPS_UNREACHABLE}`);
    expect(`(${errorReasonShort(e)})`).toBe(`(${UNREACHABLE_SHORT})`);
    expect(errorReasonShort(new Error('The address is taken.'))).toBe('The address is taken');
  });
});
