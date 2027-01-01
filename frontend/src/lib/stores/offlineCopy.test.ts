import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';

vi.mock('$app/env', () => ({ browser: true, dev: false }));

// The page's own config read: `reads` counts them, `answer` is what the worker and HOPS make of one.
const { reads, answer } = vi.hoisted(() => ({ reads: { n: 0 }, answer: { of: async (): Promise<unknown> => null } }));
vi.mock('#lib/utils/api.ts', async (original) => ({
  ...(await original<typeof import('#lib/utils/api.ts')>()),
  getConfig: () => {
    reads.n++;
    return answer.of();
  }
}));

import { offlineCopy, offlineCopyLine, HTTPS_GUIDE_URL, startOfflineCopy, OFFLINE_COPY_FAILED, OFFLINE_COPY_OFF_SIGNED_IN, OFFLINE_COPY_UPDATE_FAILED } from './offlineCopy';
import { config, configError } from './config';
import { toast } from './toast';
import type { Config } from '#lib/types/index.ts';

const VISITORS = { format: 1, dashboards: [], signedOutView: true } as unknown as Config;
const ADMINS = { format: 1, dashboards: [] } as unknown as Config;

/** The addresses this browser keeps a copy of, as the worker's caches hold them. */
let kept = new Set<string>();
/** A read that passes through the worker and is kept. */
const readAndKept = async () => {
  kept.add('/api/config');
  return VISITORS;
};

class FakeWorker extends EventTarget {
  state = 'installing';
  to(state: string) {
    this.state = state;
    this.dispatchEvent(new Event('statechange'));
  }
}

function registration(parts: { installing?: FakeWorker; active?: FakeWorker }) {
  const reg = new EventTarget() as EventTarget & Record<string, unknown>;
  reg.installing = parts.installing ?? null;
  reg.waiting = null;
  reg.active = parts.active ?? null;
  return reg;
}

function stubRegister(register: (url: string, options?: RegistrationOptions) => Promise<unknown>) {
  Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: { register } });
}

describe('offline copy', () => {
  beforeEach(() => {
    offlineCopy.set('checking');
    toast.clear();
    kept = new Set(['/api/config']);
    vi.stubGlobal('caches', { match: async (url: string) => (kept.has(url) ? new Response('{}') : undefined) });
    reads.n = 0;
    answer.of = readAndKept;
    config.set(VISITORS);
    configError.set(null);
  });
  afterEach(async () => {
    delete (navigator as unknown as Record<string, unknown>).serviceWorker;
    await startOfflineCopy(); // with no worker: the test's own stops following the page's dashboards
    vi.unstubAllGlobals();
  });

  const toasts = () => get(toast).map((t) => t.message);
  const settled = (state: string) => vi.waitFor(() => expect(get(offlineCopy)).toBe(state));

  it('plain http: says what it needs, with no failure toast', async () => {
    vi.stubGlobal('isSecureContext', false);
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('needs-https');
    expect(toasts()).toEqual([]);
  });

  it('already installed, the dashboards kept: ready, with no read of its own', async () => {
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await settled('ready');
    expect(reads.n).toBe(0);
  });

  it('is registered as a module, the form it is built in', async () => {
    const register = vi.fn(async () => registration({ active: new FakeWorker() }));
    stubRegister(register);
    await startOfflineCopy();
    expect(register).toHaveBeenCalledExactlyOnceWith('/service-worker.js', { type: 'module' });
  });

  it('first install: ready once it activates', async () => {
    const worker = new FakeWorker();
    stubRegister(async () => registration({ installing: worker }));
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('checking');
    worker.to('activated');
    await settled('ready');
  });

  it("the first visit: not ready until a dashboard is kept, which the page's own read through the worker does", async () => {
    kept.clear(); // the page read its dashboards before there was a worker
    let answered = () => {};
    answer.of = () => new Promise((resolve) => (answered = () => resolve(readAndKept())));
    const worker = new FakeWorker();
    stubRegister(async () => registration({ installing: worker }));
    await startOfflineCopy();
    worker.to('activated');
    expect(get(offlineCopy)).toBe('checking');
    await vi.waitFor(() => expect(reads.n).toBe(1));
    expect(get(offlineCopy)).toBe('checking');
    answered();
    await settled('ready');
    expect(reads.n).toBe(1);
    expect(toasts()).toEqual([]);
  });

  it("after an upgrade: the new worker drops the old build's copies, so they are read again before it says ready", async () => {
    const reg = registration({ active: new FakeWorker() });
    stubRegister(async () => reg);
    await startOfflineCopy();
    await settled('ready');
    const update = new FakeWorker();
    reg.installing = update;
    reg.dispatchEvent(new Event('updatefound'));
    kept.clear(); // its activate step
    const said: string[] = [];
    const stop = offlineCopy.subscribe((s) => said.push(s));
    update.to('activated');
    await vi.waitFor(() => expect(reads.n).toBe(1));
    await settled('ready');
    stop();
    expect(said).toEqual(['ready', 'checking', 'ready']);
    expect([...kept]).toEqual(['/api/config']);
  });

  it('waits for the page to have its dashboards: a first load still on its way is not read over', async () => {
    kept.clear();
    config.set(null);
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await new Promise((r) => setTimeout(r, 0));
    expect(reads.n).toBe(0);
    expect(get(offlineCopy)).toBe('checking');
    config.set(VISITORS);
    await settled('ready');
  });

  it('no dashboards here and HOPS is down (a first visit cut off before its copy was kept): not said to be on its way', async () => {
    kept.clear();
    config.set(null);
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    configError.set("Can't reach the HOPS server"); // the page's own load has failed, and it says so itself
    expect(offlineCopyLine(get(offlineCopy), false).text).toMatch(/^couldn't be saved/);
    expect(toasts()).toEqual([]);
    configError.set(null); // a new load starts
    expect(get(offlineCopy)).toBe('checking');
    config.set(VISITORS);
    await settled('ready');
  });

  it('read, but nothing was kept (storage full, or an answer that may not be kept): said on screen, once', async () => {
    kept.clear();
    answer.of = async () => VISITORS;
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await settled('failed');
    config.set({ ...VISITORS });
    await new Promise((r) => setTimeout(r, 0));
    expect(reads.n).toBe(1);
    expect(toasts()).toEqual([OFFLINE_COPY_FAILED]);
  });

  it("the read got no answer: never ready, with no toast beside the page's own notice; ready once a later read is kept", async () => {
    kept.clear();
    answer.of = async () => {
      throw new Error("Can't reach the HOPS server");
    };
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await settled('failed');
    expect(toasts()).toEqual([]);
    kept.add('/api/config');
    config.set({ ...VISITORS });
    await settled('ready');
  });

  it("signed in: nothing is read (an admin's answer is never kept); signing out keeps the dashboards again", async () => {
    kept.clear();
    config.set(ADMINS);
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await new Promise((r) => setTimeout(r, 0));
    expect(reads.n).toBe(0);
    expect(offlineCopyLine(get(offlineCopy), true).text).toMatch(/^off while you're signed in/);
    config.set(null); // forgetSignedInView, then the signed-out read
    expect(get(offlineCopy)).toBe('checking');
    config.set(VISITORS);
    await settled('ready');
    expect(reads.n).toBe(1);
  });

  it("signed in in another tab: the answer is the admin's, never kept, so it says the copy is off, not ready", async () => {
    kept.clear();
    answer.of = async () => ADMINS;
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await vi.waitFor(() => expect(reads.n).toBe(1));
    await new Promise((r) => setTimeout(r, 0));
    // This tab doesn't know of the sign-in (false): its line must hold all the same.
    expect(offlineCopyLine(get(offlineCopy), false).text).toBe(OFFLINE_COPY_OFF_SIGNED_IN);
    // Nor when the page's own later read gets the admin's answer.
    config.set(ADMINS);
    expect(offlineCopyLine(get(offlineCopy), false).text).toBe(OFFLINE_COPY_OFF_SIGNED_IN);
    expect(toasts()).toEqual([]);
    // Signed out there: this tab reads the visitors' dashboards again, and they are kept.
    answer.of = readAndKept;
    config.set(VISITORS);
    await settled('ready');
  });

  it('ready, then a later read that could not be kept, nor the one more it asks for: said on screen once, no longer ready', async () => {
    kept.clear();
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await settled('ready');
    expect(reads.n).toBe(1);
    kept.clear(); // storage full: the worker drops the older copy too, and can keep no other
    answer.of = async () => VISITORS;
    config.set({ ...VISITORS });
    config.set({ ...VISITORS }); // the page may read again meanwhile: still one more read, one message
    await settled('failed');
    config.set({ ...VISITORS });
    await new Promise((r) => setTimeout(r, 0));
    expect(reads.n).toBe(2);
    expect(toasts()).toEqual([OFFLINE_COPY_FAILED]);
  });

  it("R37-3: ready, then signed in in another tab (its read drops the copy): says the copy is off, with no failure message", async () => {
    kept.clear();
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    await settled('ready');
    expect(reads.n).toBe(1);
    kept.clear(); // the page's read on its return got the admin's answer; the page still holds the visitors' dashboards
    answer.of = async () => ADMINS;
    config.set({ ...VISITORS });
    await settled('signed-in');
    expect(offlineCopyLine(get(offlineCopy), false).text).toBe(OFFLINE_COPY_OFF_SIGNED_IN);
    expect(toasts()).toEqual([]);
  });

  it('an install that fails is said on screen, once', async () => {
    const worker = new FakeWorker();
    const reg = registration({ installing: worker });
    stubRegister(async () => reg);
    await startOfflineCopy();
    reg.installing = null;
    worker.to('redundant');
    expect(get(offlineCopy)).toBe('failed');
    expect(toasts()).toEqual([OFFLINE_COPY_FAILED]);
  });

  it('a failed update over a working copy is said too', async () => {
    const reg = registration({ active: new FakeWorker() });
    stubRegister(async () => reg);
    await startOfflineCopy();
    const update = new FakeWorker();
    reg.installing = update;
    reg.dispatchEvent(new Event('updatefound'));
    reg.installing = null;
    update.to('redundant');
    // The older copy is still active: said as an update that failed, not as no copy.
    expect(get(offlineCopy)).toBe('update-failed');
    expect(toasts()).toEqual([OFFLINE_COPY_UPDATE_FAILED]);
  });

  it('replaced by a newer worker is not a failure', async () => {
    const worker = new FakeWorker();
    const reg = registration({ installing: worker });
    stubRegister(async () => reg);
    await startOfflineCopy();
    reg.installing = new FakeWorker();
    worker.to('redundant');
    expect(get(offlineCopy)).toBe('checking');
    expect(toasts()).toEqual([]);
  });

  it('a refused registration is said on screen', async () => {
    stubRegister(async () => {
      throw new Error('refused');
    });
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('failed');
    expect(toasts()).toEqual([OFFLINE_COPY_FAILED]);
  });

  it('a browser that blocks service workers (SecurityError): unavailable, no toast', async () => {
    stubRegister(async () => {
      throw new DOMException('The operation is insecure.', 'SecurityError');
    });
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('unavailable');
    expect(toasts()).toEqual([]);
  });

  it('any other DOMException refusal is still a failure, said on screen', async () => {
    stubRegister(async () => {
      throw new DOMException('Bad script', 'TypeError');
    });
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('failed');
    expect(toasts()).toEqual([OFFLINE_COPY_FAILED]);
  });

  it('registration blocked without an answer: unavailable, not failed', async () => {
    stubRegister(async () => undefined);
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('unavailable');
    expect(toasts()).toEqual([]);
  });
});

describe('offline copy wording in About HOPS', () => {
  it('says ready only to a signed-out browser: a signed-in one keeps no copy of the dashboards', () => {
    expect(offlineCopyLine('ready', false)).toEqual({
      text: 'ready. If the HOPS server is down, this browser can still open your dashboards.',
      tone: 'normal'
    });
    expect(offlineCopyLine('ready', true)).toEqual({
      text: "off while you're signed in, so this browser keeps no copy of private settings.",
      tone: 'normal'
    });
  });
  it('needs https: says why in plain words, with a link to the HTTPS guide', () => {
    const line = offlineCopyLine('needs-https', false);
    expect(line.text).toBe('off. Browsers only keep an offline copy of a site opened with https://, and this HOPS is opened with http://.');
    expect(line.link?.href).toBe(HTTPS_GUIDE_URL);
    expect(HTTPS_GUIDE_URL).toMatch(/DEPLOY-DETAILS\.md#https$/);
  });
  it('still says a problem as it is while signed in; failures are errors, never calm', () => {
    expect(offlineCopyLine('failed', true).tone).toBe('error');
    expect(offlineCopyLine('failed', true).text).toMatch(/^couldn't be saved, so if the HOPS server is down/);
    expect(offlineCopyLine('update-failed', false).tone).toBe('error');
    expect(offlineCopyLine('update-failed', false).text).toMatch(/^couldn't be updated\. The previous copy is still kept/);
    expect(offlineCopyLine('unavailable', true).tone).toBe('normal');
    expect(offlineCopyLine('checking', true).text).toBe('being set up in this browser…');
  });
  it('every state says what the copy does for the user (no bare one-word state)', () => {
    for (const s of ['checking', 'ready', 'needs-https', 'unavailable', 'signed-in', 'failed', 'update-failed'] as const) {
      expect(offlineCopyLine(s, false).text.length).toBeGreaterThan(20);
    }
  });
});
