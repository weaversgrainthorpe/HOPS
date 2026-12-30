import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';

vi.mock('$app/env', () => ({ browser: true, dev: false }));

import { offlineCopy, offlineCopyLine, HTTPS_GUIDE_URL, startOfflineCopy, OFFLINE_COPY_FAILED, OFFLINE_COPY_UPDATE_FAILED } from './offlineCopy';
import { toast } from './toast';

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
  });
  afterEach(() => {
    delete (navigator as unknown as Record<string, unknown>).serviceWorker;
    vi.unstubAllGlobals();
  });

  const toasts = () => get(toast).map((t) => t.message);

  it('plain http: says what it needs, with no failure toast', async () => {
    vi.stubGlobal('isSecureContext', false);
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('needs-https');
    expect(toasts()).toEqual([]);
  });

  it('already installed: ready', async () => {
    stubRegister(async () => registration({ active: new FakeWorker() }));
    await startOfflineCopy();
    expect(get(offlineCopy)).toBe('ready');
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
    expect(get(offlineCopy)).toBe('ready');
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
    expect(HTTPS_GUIDE_URL).toMatch(/DEPLOY\.md#https$/);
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
    for (const s of ['checking', 'ready', 'needs-https', 'unavailable', 'failed', 'update-failed'] as const) {
      expect(offlineCopyLine(s, false).text.length).toBeGreaterThan(20);
    }
  });
});
