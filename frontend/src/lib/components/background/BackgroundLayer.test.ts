import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { presetUrl } from '#lib/utils/presetUrl.ts';
import BackgroundLayer from './BackgroundLayer.svelte';
import type { Background } from '#lib/types/index.ts';
import { RANDOM_POOL } from './backgroundTransitions';
import { config } from '#lib/stores/config.ts';

// Phase 3.2b step 13: a background's pictures are pointers, drawn from the dashboard's entries. Each address a test
// uses is one of yours (`pic`), its entry held with a stored dashboard (the layer falls back to those entries).
const pointers = new Map<string, string>();
function pic(address: string): string {
  if (!pointers.has(address)) pointers.set(address, `yours:${pointers.size + 1}`);
  config.set({ dashboards: [{ id: 'bg', name: 'D', path: '/bg', position: 0, revision: 1, adminOnly: false, tabs: [], backgrounds: [...pointers].map(([a, ref]) => ({ ref, address: a })) }] } as never);
  return pointers.get(address)!;
}

// jsdom never loads images, so a fake Image lets each test decide when a
// preload succeeds or fails, and records the order things happened in.
const events: string[] = [];
class FakeImage {
  static all: FakeImage[] = [];
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  private _src = '';
  constructor() {
    FakeImage.all.push(this);
  }
  set src(v: string) {
    this._src = v;
    events.push(`preload:${v}`);
  }
  get src() {
    return this._src;
  }
  load() {
    this.onload?.();
  }
  fail() {
    this.onerror?.();
  }
}

/** The latest preload of `url`. */
function img(url: string): FakeImage {
  const found = [...FakeImage.all].reverse().find((i) => i.src === url);
  if (!found) throw new Error(`no preload of ${url}; preloads: ${FakeImage.all.map((i) => i.src).join(', ')}`);
  return found;
}

async function settle() {
  await tick();
  await tick();
}

function root(container: HTMLElement): HTMLElement {
  const el = container.querySelector<HTMLElement>('.background-root');
  if (!el) throw new Error('no .background-root rendered');
  return el;
}

function bgImages(container: HTMLElement): string[] {
  return [...container.querySelectorAll<HTMLElement>('.background-layer')].map((l) => l.style.backgroundImage);
}

function visibleImage(container: HTMLElement): string {
  return container.querySelector<HTMLElement>('.background-layer.visible')?.style.backgroundImage ?? '';
}

const slideshow = (images: string[], extra: Partial<Background> = {}): Background => ({
  kind: 'slideshow',
  images: images.map(pic),
  interval: 10,
  transition: 'crossfade',
  transitionDuration: 1,
  ...extra
});

describe('BackgroundLayer', () => {
  beforeEach(() => {
    FakeImage.all = [];
    events.length = 0;
    vi.stubGlobal('Image', FakeImage);
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    config.set(null);
    pointers.clear();
  });

  it('viewport scope is fixed full-viewport; box scope fills its parent', async () => {
    const bg: Background = { kind: 'colour', color: '#123456' };
    const v = render(BackgroundLayer, { background: bg, scope: 'viewport' });
    expect(root(v.container).classList.contains('scope-viewport')).toBe(true);
    expect(root(v.container).classList.contains('scope-box')).toBe(false);
    v.unmount();
    const b = render(BackgroundLayer, { background: bg, scope: 'box' });
    expect(root(b.container).classList.contains('scope-box')).toBe(true);
    expect(root(b.container).classList.contains('scope-viewport')).toBe(false);
  });

  it('is decorative (aria-hidden)', () => {
    const { container } = render(BackgroundLayer, { background: { kind: 'colour', color: '#000' }, scope: 'box' });
    expect(root(container).getAttribute('aria-hidden')).toBe('true');
  });

  it('renders nothing for no background of its own, or one with no kind', () => {
    const a = render(BackgroundLayer, { background: { kind: '' } as unknown as Background, scope: 'box' });
    expect(a.container.querySelector('.background-root')).toBeNull();
    a.unmount();
    const b = render(BackgroundLayer, { background: undefined, scope: 'box' });
    expect(b.container.querySelector('.background-root')).toBeNull();
  });

  it('animate=false shows the first image still: no interval, no transition', async () => {
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg'], { transition: 'kenburns' }),
      scope: 'box',
      animate: false
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    expect(visibleImage(container)).toBe('url("/pictures/a.jpg")');
    expect(vi.getTimerCount()).toBe(0);
    const layers = container.querySelectorAll('.background-layer');
    for (const l of layers) {
      expect(l.classList.contains('transition-none')).toBe(true);
      expect(l.className).not.toMatch(/kenburns/);
    }
    vi.advanceTimersByTime(60_000);
    await settle();
    expect(FakeImage.all.map((i) => i.src)).toEqual(['/pictures/a.jpg']);
  });

  it('animate=true advances through the slides with one interval', async () => {
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg']),
      scope: 'viewport',
      animate: true
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    expect(vi.getTimerCount()).toBe(1);
    vi.advanceTimersByTime(10_000);
    await settle();
    img('/pictures/b.jpg').load();
    await settle();
    expect(visibleImage(container)).toBe('url("/pictures/b.jpg")');
    expect(vi.getTimerCount()).toBe(1);
  });

  it('clamps slideshow timing: a 0.1 s or negative interval ticks every 5 s, never faster', async () => {
    for (const interval of [0.1, -5]) {
      FakeImage.all = [];
      const r = render(BackgroundLayer, {
        background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg'], { interval }),
        scope: 'viewport',
        animate: true
      });
      await settle();
      img('/pictures/a.jpg').load();
      await settle();
      vi.advanceTimersByTime(4_999);
      await settle();
      expect(FakeImage.all.some((i) => i.src === '/pictures/b.jpg'), `interval ${interval}: no swap before 5 s`).toBe(false);
      vi.advanceTimersByTime(1);
      await settle();
      expect(img('/pictures/b.jpg'), `interval ${interval}: swap at 5 s`).toBeTruthy();
      r.unmount();
    }
  });

  it('clamps slideshow timing: a huge transitionDuration reaches the styles and the curtain timeout as 5 s', async () => {
    const r = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg'], { transition: 'curtain', transitionDuration: 1e9 }),
      scope: 'viewport',
      animate: true
    });
    await settle();
    for (const l of r.container.querySelectorAll<HTMLElement>('.background-layer')) {
      expect(l.style.getPropertyValue('--transition-duration')).toBe('5s');
    }
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    img('/pictures/b.jpg').load();
    await settle();
    const curtain = r.container.querySelector<HTMLElement>('.curtain-overlay');
    expect(curtain).not.toBeNull();
    expect(curtain!.style.getPropertyValue('--transition-duration')).toBe('5s');
    vi.advanceTimersByTime(5_000);
    await settle();
    expect(r.container.querySelector('.curtain-overlay')).toBeNull();
  });

  it('toggling animate off clears every timer at once', async () => {
    const onError = vi.fn();
    const r = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg'], { transition: 'curtain' }),
      scope: 'box',
      animate: true,
      onError
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    img('/pictures/b.jpg').load();
    await settle();
    // interval + curtain timeout both pending
    expect(vi.getTimerCount()).toBe(2);
    await r.rerender({ animate: false });
    await settle();
    expect(vi.getTimerCount()).toBe(0);
    const before = FakeImage.all.length;
    vi.advanceTimersByTime(120_000);
    await settle();
    // no slide callback ran after the toggle (an initial re-preload of the first image is allowed)
    expect(FakeImage.all.slice(before).length).toBe(0);
    expect(r.container.querySelector('.curtain-overlay')).toBeNull();
    expect(onError).not.toHaveBeenCalled();
  });

  it('animate off then on resumes at the current image (no restart, no re-preload)', async () => {
    const r = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg', '/pictures/c.jpg']),
      scope: 'box',
      animate: true
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    img('/pictures/b.jpg').load();
    await settle();
    await r.rerender({ animate: false });
    await settle();
    expect(vi.getTimerCount()).toBe(0);
    const before = FakeImage.all.length;
    await r.rerender({ animate: true });
    await settle();
    expect(visibleImage(r.container)).toBe('url("/pictures/b.jpg")');
    expect(FakeImage.all.length).toBe(before);
    vi.advanceTimersByTime(10_000);
    await settle();
    expect(img('/pictures/c.jpg')).toBeTruthy();
  });

  it('paused from the start loads nothing; unpausing loads the first image', async () => {
    const r = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg']),
      scope: 'viewport',
      animate: true,
      paused: true
    });
    await settle();
    vi.advanceTimersByTime(60_000);
    expect(FakeImage.all.length).toBe(0);
    expect(vi.getTimerCount()).toBe(0);
    await r.rerender({ paused: false });
    await settle();
    expect(img('/pictures/a.jpg')).toBeTruthy();
  });

  it('unmount clears the curtain timeout (and the interval)', async () => {
    const r = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg'], { transition: 'curtain' }),
      scope: 'viewport',
      animate: true
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    img('/pictures/b.jpg').load();
    await settle();
    expect(r.container.querySelector('.curtain-overlay')).not.toBeNull();
    expect(vi.getTimerCount()).toBe(2);
    r.unmount();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('unmount cancels an in-flight preload download', async () => {
    const r = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg']),
      scope: 'viewport',
      animate: true
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    const inFlight = img('/pictures/b.jpg');
    r.unmount();
    expect(inFlight.src).toBe('');
    expect(inFlight.onload).toBeNull();
    expect(inFlight.onerror).toBeNull();
  });

  it('preloads the next image before swapping to it', async () => {
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg']),
      scope: 'viewport',
      animate: true
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    // Preload started, but nothing swapped yet: the hidden layer holds no b.jpg.
    expect(events).toContain('preload:/pictures/b.jpg');
    expect(bgImages(container).some((s) => s.includes('b.jpg'))).toBe(false);
    expect(visibleImage(container)).toBe('url("/pictures/a.jpg")');
    img('/pictures/b.jpg').load();
    await settle();
    expect(visibleImage(container)).toBe('url("/pictures/b.jpg")');
  });

  it('a failed preload reports the url and skips that slide without a blank', async () => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg', '/pictures/c.jpg']),
      scope: 'viewport',
      animate: true,
      onError
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    img('/pictures/b.jpg').fail();
    await settle();
    expect(onError).toHaveBeenCalledWith(pic('/pictures/b.jpg'));
    expect(visibleImage(container)).toBe('url("/pictures/a.jpg")');
    img('/pictures/c.jpg').load();
    await settle();
    expect(visibleImage(container)).toBe('url("/pictures/c.jpg")');
  });

  // Task 9.39 (A39-1): HOPS can't be reached for some seconds just as the next background is due. Nothing kept a list
  // of those that failed may stop the slideshow: once HOPS is back it goes on, with every background.
  it('HOPS away for a moment as the next background is due: the slideshow goes on once it is back', async () => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg', '/pictures/c.jpg']),
      scope: 'viewport',
      animate: true,
      onError
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    img('/pictures/b.jpg').fail();
    img('/pictures/c.jpg').fail();
    await settle();
    // The one shown stays, both are reported, and nothing is asked for again before the next one is due.
    expect(visibleImage(container)).toBe('url("/pictures/a.jpg")');
    expect(onError.mock.calls.map((c) => c[0])).toEqual([pic('/pictures/b.jpg'), pic('/pictures/c.jpg')]);
    const asked = FakeImage.all.length;
    vi.advanceTimersByTime(9_999);
    expect(FakeImage.all.length).toBe(asked);
    // HOPS is back.
    for (const next of ['b', 'c', 'a', 'b']) {
      FakeImage.all = [];
      vi.advanceTimersByTime(10_000);
      img(`/pictures/${next}.jpg`).load();
      await settle();
      expect(visibleImage(container)).toBe(`url("/pictures/${next}.jpg")`);
    }
  });

  it('those that failed while HOPS was away are tried again when their turn comes, though others still show', async () => {
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg', '/pictures/c.jpg']),
      scope: 'viewport',
      animate: true
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    // b fails; c shows (this browser had kept it); a; then b's turn again.
    vi.advanceTimersByTime(10_000);
    img('/pictures/b.jpg').fail();
    img('/pictures/c.jpg').load();
    await settle();
    for (const next of ['a', 'b']) {
      FakeImage.all = [];
      vi.advanceTimersByTime(10_000);
      img(`/pictures/${next}.jpg`).load();
      await settle();
      expect(visibleImage(container)).toBe(`url("/pictures/${next}.jpg")`);
    }
  });

  // Task 9.39 (R39-2): HOPS away for a moment just as a background is first shown.
  it('HOPS away as a slideshow is first shown: it shows after one interval without a reload, and goes on', async () => {
    const onLoad = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg']), scope: 'viewport', animate: true, onLoad
    });
    await settle();
    img('/pictures/a.jpg').fail();
    img('/pictures/b.jpg').fail();
    await settle();
    expect(container.querySelector('.background-fallback')).not.toBeNull();
    // HOPS is back.
    for (const next of ['a', 'b', 'a']) {
      FakeImage.all = [];
      vi.advanceTimersByTime(10_000);
      expect(FakeImage.all.map((i) => i.src)).toEqual([`/pictures/${next}.jpg`]);
      img(`/pictures/${next}.jpg`).load();
      await settle();
      expect(container.querySelector('.background-fallback')).toBeNull();
      expect(visibleImage(container)).toBe(`url("/pictures/${next}.jpg")`);
    }
    expect(onLoad).toHaveBeenCalledWith(pic('/pictures/a.jpg')); // so Edit mode's "couldn't be loaded" goes
  });

  // Task 9.28, R30-4: all 20 were asked for again at every retry, for as long as the page was open.
  it('every background of a slideshow gone: after the first showing, one is asked for an interval, each in its turn', async () => {
    const urls = Array.from({ length: 20 }, (_, i) => `/pictures/p${i}.jpg`);
    const props = { background: { ...slideshow(urls), interval: 5 }, scope: 'viewport' as const, animate: true, paused: false };
    const { container, rerender } = render(BackgroundLayer, props);
    const failAll = async () => {
      let n = 0;
      for (let i; (i = FakeImage.all[n]); n++) {
        i.fail();
        await settle();
      }
      return FakeImage.all.map((x) => x.src);
    };
    await settle();
    expect(await failAll()).toEqual(urls); // the first showing tries them all
    for (let n = 0; n < 21; n++) {
      FakeImage.all = [];
      vi.advanceTimersByTime(5_000);
      expect(await failAll()).toEqual([urls[n % 20]]);
      expect(container.querySelector('.background-fallback')).not.toBeNull();
    }
    // Shown again after a tab's own background covered it: one here too.
    FakeImage.all = [];
    await rerender({ ...props, paused: true });
    await rerender({ ...props, paused: false });
    await settle();
    expect(await failAll()).toEqual([urls[1]]);
    // One is back: it shows, and the slideshow goes on.
    FakeImage.all = [];
    vi.advanceTimersByTime(5_000);
    img(urls[2]).load();
    await settle();
    expect(visibleImage(container)).toBe(`url("${urls[2]}")`);
    vi.advanceTimersByTime(5_000);
    img(urls[3]).load();
    await settle();
    expect(visibleImage(container)).toBe(`url("${urls[3]}")`);
  });

  it('a single background that failed is asked for once an interval, and shows when HOPS answers', async () => {
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic('/pictures/a.jpg') }, scope: 'viewport'
    });
    await settle();
    img('/pictures/a.jpg').fail();
    await settle();
    for (let n = 0; n < 3; n++) {
      FakeImage.all = [];
      vi.advanceTimersByTime(29_999);
      expect(FakeImage.all.length).toBe(0);
      vi.advanceTimersByTime(1);
      expect(FakeImage.all.length).toBe(1);
      if (n < 2) img('/pictures/a.jpg').fail();
      await settle();
    }
    img('/pictures/a.jpg').load();
    await settle();
    expect(visibleImage(container)).toBe('url("/pictures/a.jpg")');
    expect(vi.getTimerCount()).toBe(0); // it shows: nothing more is asked for
  });

  it("nothing is asked for again while a tab's own background covers it (paused); it is asked for once when it shows again, whatever else changes", async () => {
    const props = { background: slideshow(['/pictures/a.jpg']), scope: 'viewport' as const, animate: true, paused: false };
    const { rerender, unmount } = render(BackgroundLayer, props);
    await settle();
    img('/pictures/a.jpg').fail();
    await settle();
    FakeImage.all = [];
    await rerender({ ...props, animate: false }); // the try that is waiting stays the only one
    await settle();
    expect(FakeImage.all.length).toBe(0);
    await rerender({ ...props, paused: true });
    vi.advanceTimersByTime(60_000);
    expect(FakeImage.all.length).toBe(0);
    await rerender({ ...props, paused: false });
    await settle();
    expect(FakeImage.all.length).toBe(1);
    img('/pictures/a.jpg').fail();
    await settle();
    expect(vi.getTimerCount()).toBe(1);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('an invalid url calls onError and shows the fallback colour', async () => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic('javascript:alert(1)') },
      scope: 'box',
      onError,
      fallbackColor: 'rgb(1, 2, 3)'
    });
    await settle();
    expect(onError).toHaveBeenCalledWith(pic('javascript:alert(1)'));
    expect(FakeImage.all.length).toBe(0);
    const fb = container.querySelector<HTMLElement>('.background-fallback');
    expect(fb?.style.backgroundColor).toBe('rgb(1, 2, 3)');
    expect(container.innerHTML).not.toContain('javascript');
  });

  it.each([
    'data:image/png;base64,AAAA',
    'ftp://example.com/a.jpg',
    'example.com/a.jpg',
    '//evil.example/a.jpg',
    '/api/config',
    '/icons/x.png',
    // HOPS's old backgrounds folder (Task 3.12 b9): nothing HOPS stores names it since 3.11, so it is never drawn.
    '/backgrounds/x.jpg',
    '/backgrounds/../api/config'
  ])('rejects %j (onError + fallback)', async (bad) => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic(bad) },
      scope: 'box',
      onError,
      fallbackColor: '#000'
    });
    await settle();
    expect(onError).toHaveBeenCalledWith(pic(bad));
    expect(FakeImage.all.length).toBe(0);
    expect(container.querySelector('.background-fallback')).not.toBeNull();
  });

  it.each([
    ['/pictures/photo (1).jpg', 'url("/pictures/photo (1).jpg")'],
    ["/pictures/it's.jpg", 'url("/pictures/it\'s.jpg")'],
    ['/pictures/img(2).jpg', 'url("/pictures/img(2).jpg")'],
    ['/presets/a\\b.jpg', 'url("/presets/a\\\\b.jpg?v=testpresets")']
  ])('accepts %j and renders it escaped', async (good, css) => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic(good) },
      scope: 'box',
      onError
    });
    await settle();
    img(presetUrl(good)).load();
    await settle();
    expect(onError).not.toHaveBeenCalled();
    expect(visibleImage(container)).toBe(css);
  });

  it('a quote-breakout string renders inertly inside one url()', async () => {
    const evil = '/pictures/a.jpg") ; background: red; ("';
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic(evil) },
      scope: 'box'
    });
    await settle();
    img(evil).load();
    await settle();
    const layer = container.querySelector<HTMLElement>('.background-layer.visible')!;
    expect(layer.style.backgroundColor).toBe('');
    expect(layer.style.background).not.toContain('red;');
    expect(layer.style.backgroundImage.startsWith('url("/pictures/a.jpg\\")')).toBe(true);
  });

  it('accepts same-origin asset paths', async () => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/x y.jpg', '/presets/data-center.jpg'], { interval: 5 }),
      scope: 'box',
      animate: true,
      onError
    });
    await settle();
    img('/pictures/x y.jpg').load();
    await settle();
    expect(visibleImage(container)).toBe('url("/pictures/x y.jpg")');
    vi.advanceTimersByTime(5_000);
    await settle();
    // A preset is drawn (and preloaded) with this build's version, so a changed picture is never stale.
    img('/presets/data-center.jpg?v=testpresets').load();
    await settle();
    expect(visibleImage(container)).toBe('url("/presets/data-center.jpg?v=testpresets")');
    expect(onError).not.toHaveBeenCalled();
  });

  // Task 166 (owner, NE17): a background HOPS couldn't copy (still a web address) is never loaded from
  // the other site: no preload, no CSS url() of it; it is reported (the edit-mode mark), and the
  // slideshow goes on with HOPS's own pictures, or the fallback colour shows.
  it('never loads a web address: reported, skipped, never in a preload or a url()', async () => {
    const onError = vi.fn();
    const web = 'https://example.com/x y.jpg';
    const { container } = render(BackgroundLayer, {
      background: slideshow([web, '/presets/data-center.jpg', 'http://192.0.2.4/b.png'], { interval: 5 }),
      scope: 'box',
      animate: true,
      onError
    });
    await settle();
    expect(onError).toHaveBeenCalledWith(pic(web));
    expect(onError).toHaveBeenCalledWith(pic('http://192.0.2.4/b.png'));
    img('/presets/data-center.jpg?v=testpresets').load();
    await settle();
    vi.advanceTimersByTime(20_000);
    await settle();
    expect(FakeImage.all.map((i) => i.src).filter((s) => /^https?:/i.test(s))).toEqual([]);
    expect(bgImages(container).filter((u) => /https?:/i.test(u))).toEqual([]);
    expect(visibleImage(container)).toBe('url("/presets/data-center.jpg?v=testpresets")');
  });

  it('a single background still at a web address shows the fallback colour, never the address', async () => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic('https://example.com/sky.jpg') },
      scope: 'box',
      onError,
      fallbackColor: '#000'
    });
    await settle();
    expect(onError).toHaveBeenCalledWith(pic('https://example.com/sky.jpg'));
    expect(FakeImage.all.length).toBe(0);
    expect(container.innerHTML).not.toContain('example.com');
    expect(container.querySelector('.background-fallback')).not.toBeNull();
  });

  it('a single image that fails to load reports it and shows the fallback colour', async () => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic('/pictures/gone.jpg') },
      scope: 'box',
      onError,
      fallbackColor: 'rgb(9, 9, 9)'
    });
    await settle();
    img('/pictures/gone.jpg').fail();
    await settle();
    expect(onError).toHaveBeenCalledWith(pic('/pictures/gone.jpg'));
    expect(container.querySelector<HTMLElement>('.background-fallback')?.style.backgroundColor).toBe('rgb(9, 9, 9)');
  });

  it('every slide failing shows the fallback colour, and asks again after one interval', async () => {
    const onError = vi.fn();
    const { container } = render(BackgroundLayer, {
      background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg']),
      scope: 'box',
      animate: true,
      onError,
      fallbackColor: 'rgb(4, 4, 4)'
    });
    await settle();
    img('/pictures/a.jpg').fail();
    await settle();
    img('/pictures/b.jpg').fail();
    await settle();
    expect(onError).toHaveBeenCalledTimes(2);
    expect(container.querySelector<HTMLElement>('.background-fallback')?.style.backgroundColor).toBe('rgb(4, 4, 4)');
    // Task 9.39 (R39-2): this line held "no timer is left", so the plain colour stayed until a reload.
    FakeImage.all = [];
    vi.advanceTimersByTime(9_999);
    expect(FakeImage.all.length).toBe(0);
    vi.advanceTimersByTime(1);
    expect(FakeImage.all.map((i) => i.src)).toEqual(['/pictures/a.jpg']);
  });

  it('the background\'s opacity applies to the layer root only', async () => {
    const { container } = render(BackgroundLayer, {
      background: { ...slideshow(['/pictures/a.jpg', '/pictures/b.jpg']), opacity: 0.4 },
      scope: 'box'
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    expect(root(container).style.opacity).toBe('0.4');
    for (const l of container.querySelectorAll<HTMLElement>('.background-layer')) {
      expect(l.style.opacity).toBe('');
    }
  });

  it('keeps the fit behaviour', async () => {
    const { container } = render(BackgroundLayer, {
      background: { kind: 'picture', picture: pic('/pictures/a.jpg'), fit: 'fill' },
      scope: 'viewport'
    });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    expect(container.querySelector<HTMLElement>('.background-layer.visible')?.style.backgroundSize).toBe('100% 100%');
  });

  // ---- how a change looks (Task 9.39) ----

  const layers = (container: HTMLElement) => [...container.querySelectorAll<HTMLElement>('.background-layer')];
  /** The effect each layer is drawn with, and whether it is the one shown. */
  const states = (container: HTMLElement) =>
    layers(container).map((l) => ({
      effect: /transition-([a-z-]+)/.exec(l.className)?.[1],
      visible: l.classList.contains('visible'),
      settling: l.classList.contains('settling')
    }));

  /** A 2-background slideshow, its first shown, ready for the change. */
  async function atChange(transition: Background['transition']) {
    const r = render(BackgroundLayer, { background: slideshow(['/pictures/a.jpg', '/pictures/b.jpg'], { transition }), scope: 'viewport', animate: true });
    await settle();
    img('/pictures/a.jpg').load();
    await settle();
    vi.advanceTimersByTime(10_000);
    await settle();
    return r.container;
  }

  // A39-4: the browser moves a layer from the look it was last laid out with. Random's new effect must be laid out at
  // rest first (nothing moving), or the change starts from the effect before: a plain fade, or an instant cut.
  it('Random: both layers are laid out at rest in the new effect before the change to the next background', async () => {
    const container = await atChange('random');
    const before = states(container)[0].effect;
    const laidOut: ReturnType<typeof states>[] = [];
    const width = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(() => {
      laidOut.push(states(container));
      return 0;
    });
    img('/pictures/b.jpg').load();
    width.mockRestore();
    await settle();
    const after = states(container);
    const effect = after[0].effect;
    expect(RANDOM_POOL).toContain(effect);
    expect(effect).not.toBe(before);
    expect(laidOut).toEqual([[{ effect, visible: true, settling: true }, { effect, visible: false, settling: true }]]);
    expect(after).toEqual([{ effect, visible: false, settling: false }, { effect, visible: true, settling: false }]);
  });

  it('a chosen effect is already at rest: nothing is laid out twice', async () => {
    const container = await atChange('circle');
    const width = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get');
    img('/pictures/b.jpg').load();
    expect(width).not.toHaveBeenCalled();
    width.mockRestore();
    await settle();
    expect(states(container)).toEqual([{ effect: 'circle', visible: false, settling: false }, { effect: 'circle', visible: true, settling: false }]);
  });

  // A39-7: Fade black goes through black, whatever is behind the background (a light page, the dashboard's own).
  it('Fade black: a black cover over both layers for the time of the change, and only then', async () => {
    const container = await atChange('fade-black');
    expect(container.querySelector('.black-overlay')).toBeNull();
    img('/pictures/b.jpg').load();
    await settle();
    expect(container.querySelector<HTMLElement>('.black-overlay')?.style.getPropertyValue('--transition-duration')).toBe('1s');
    vi.advanceTimersByTime(1_000);
    await settle();
    expect(container.querySelector('.black-overlay')).toBeNull();
  });

  // jsdom draws nothing, so what each effect's rules say is read from the component's own styles.
  const css = (readFileSync(resolve(process.cwd(), 'src/lib/components/background/BackgroundLayer.svelte'), 'utf8').split('<style>')[1] ?? '')
    .replace(/\/\*[\s\S]*?\*\//g, '');
  const rule = (selector: string): string => {
    const at = css.indexOf(`${selector} {`);
    if (at < 0) throw new Error(`no rule ${selector}`);
    return css.slice(css.indexOf('{', at) + 1, css.indexOf('}', at)).replace(/\s+/g, ' ').trim();
  };

  it('the styles: at rest nothing moves', () => {
    expect(rule('.background-layer.settling')).toBe('transition: none !important; animation: none !important;');
  });

  it('the styles: Fade black changes the backgrounds at half time, when the cover is fully black', () => {
    expect(rule('.background-layer.transition-fade-black')).toBe('transition: opacity 0s linear calc(var(--transition-duration, 1.5s) / 2);');
    expect(rule('.background-layer.transition-fade-black.visible')).toBe('opacity: 1;');
    expect(rule('.black-overlay')).toMatch(/background: #000;.*opacity: 0;.*animation: throughBlack var\(--transition-duration, 1\.5s\)/);
    expect(css.replace(/\s+/g, ' ')).toContain('@keyframes throughBlack { 0% { opacity: 0; } 50% { opacity: 1; } 100% { opacity: 0; } }');
  });

  it('the styles: Wipe keeps the old background whole, under the new one, until the wipe is over', () => {
    const old = rule('.background-layer.transition-wipe');
    expect(old).not.toMatch(/clip-path/);
    expect(old).toMatch(/transition: opacity 0s linear var\(--transition-duration, 1\.5s\);/);
    const zOf = (r: string) => Number(/z-index: (-?\d+)/.exec(r)?.[1]);
    expect(zOf(rule('.background-layer.transition-wipe.visible'))).toBeGreaterThan(zOf(old));
    expect(rule('.background-layer.transition-wipe.visible')).toMatch(/opacity: 1;.*transition: none;.*animation: wipe var\(--transition-duration, 1\.5s\)/);
  });

  // A39-6: the hint says the Transition duration applies to every effect but Instant.
  it('the styles: every effect that takes time takes the Transition duration, Ken Burns too', () => {
    expect(rule('.background-layer.transition-kenburns')).toMatch(/transition: opacity var\(--transition-duration, 1\.5s\) ease-in-out;/);
    for (const t of RANDOM_POOL.filter((x) => x !== 'curtain')) {
      expect(rule(`.background-layer.transition-${t}`) + rule(`.background-layer.transition-${t}.visible`), t).toContain('var(--transition-duration');
    }
  });
});
