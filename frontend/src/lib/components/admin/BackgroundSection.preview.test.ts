// Task 9.39: the Transition preview shows a slideshow's effect as the dashboard does (BackgroundLayer): Random's new
// effect starts from its own look and is never the one before, Fade black goes through black, Wipe wipes over the old
// background, and Ken Burns takes the Transition duration.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import BackgroundSection from './BackgroundSection.svelte';
import type { Background } from '#lib/types/index.ts';

vi.mock('#lib/utils/api.ts', async (orig) => {
  const f = await import('../../../test/pictureListFixture');
  return { ...(await orig<object>()), getPictureList: vi.fn().mockResolvedValue(f.pictureList([])), getPictureUsage: vi.fn().mockResolvedValue(f.pictureUsage()) };
});

/** The preview changes every 5 seconds. */
const CHANGE_MS = 5000;
const show = async (transition: Background['transition']) => {
  const { container } = render(BackgroundSection, {
    level: 'dashboard', runtime: { reducedMotion: false },
    background: { kind: 'slideshow', images: ['preset:network-grid.jpg', 'preset:dark-gradient.jpg'], interval: 42, transition, transitionDuration: 2 }
  });
  await tick();
  return container;
};
const states = (container: HTMLElement) =>
  [...container.querySelectorAll<HTMLElement>('.preview-layer')].map((l) => ({
    effect: /transition-([a-z-]+)/.exec(l.className)?.[1], visible: l.classList.contains('visible'), settling: l.classList.contains('settling')
  }));

describe('the Transition preview', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('Random: both layers are laid out at rest in a new effect before each change', async () => {
    const container = await show('random');
    for (let change = 0; change < 3; change++) {
      const before = states(container);
      const laidOut: ReturnType<typeof states>[] = [];
      const width = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(() => {
        laidOut.push(states(container));
        return 0;
      });
      vi.advanceTimersByTime(CHANGE_MS);
      width.mockRestore();
      await tick();
      const after = states(container);
      const effect = after[0].effect;
      expect(effect).not.toBe(before[0].effect);
      expect(laidOut).toEqual([before.map((l) => ({ effect, visible: l.visible, settling: true }))]);
      expect(after).toEqual(before.map((l) => ({ effect, visible: !l.visible, settling: false })));
    }
  });

  it('Fade black: a black cover for the time of the change', async () => {
    const container = await show('fade-black');
    expect(container.querySelector('.black-overlay')).toBeNull();
    vi.advanceTimersByTime(CHANGE_MS);
    await tick();
    expect(container.querySelector<HTMLElement>('.black-overlay')?.style.getPropertyValue('--transition-duration')).toBe('2s');
    vi.advanceTimersByTime(2000);
    await tick();
    expect(container.querySelector('.black-overlay')).toBeNull();
  });

  it('its styles for these effects are the dashboard\'s own', () => {
    const cssOf = (file: string) => (readFileSync(resolve(process.cwd(), 'src/lib/components', file), 'utf8').split('<style>')[1] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
    const rule = (css: string, selector: string) => {
      const at = css.indexOf(`${selector} {`);
      if (at < 0) throw new Error(`no rule ${selector}`);
      return css.slice(css.indexOf('{', at) + 1, css.indexOf('}', at)).replace(/z-index: -?\d+;/, '').replace(/\s+/g, ' ').trim();
    };
    const mine = cssOf('admin/BackgroundSection.svelte');
    const dashboard = cssOf('background/BackgroundLayer.svelte');
    for (const s of ['settling', 'transition-fade-black', 'transition-fade-black.visible', 'transition-wipe', 'transition-wipe.visible']) {
      expect(rule(mine, `.preview-layer.${s}`), s).toBe(rule(dashboard, `.background-layer.${s}`));
    }
    expect(rule(mine, '.black-overlay')).toBe(rule(dashboard, '.black-overlay'));
    expect(rule(mine, '.preview-layer.transition-kenburns')).toBe('transition: opacity var(--transition-duration, 1.5s) ease-in-out;');
  });
});
