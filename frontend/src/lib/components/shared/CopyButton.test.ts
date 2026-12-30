import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

// A Copy button for a line to paste: a copy that worked shows a tick for a moment (with a small
// turn-and-pop when motion is allowed) and a success toast; a failed copy shows no tick and the error toast.
const copyText = vi.hoisted(() => vi.fn(async (_t: string) => {}));
vi.mock('#lib/utils/clipboard.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/clipboard.ts')), copyText }));

import '#lib/icons/offline-bundle.ts'; // the icons drawn as in the app (the tick's svg is what turns)
import CopyButton from './CopyButton.svelte';
import { toast } from '#lib/stores/toast.ts';
import { globalAnimations } from '#lib/settings/globalAnimations.ts';
import { setAnimationEnv, resetDropAnimationForTests, type AnimationsMode } from '#lib/editor/drag/dropAnimation.ts';
import { COPIED_SHOW_MS, COPIED_MORPH_MS } from '#lib/editor/drag/flourishes.ts';

let anims: { el: Element; opts: KeyframeAnimationOptions }[] = [];
let reduced = false;
function motion(mode: AnimationsMode = 'on') {
  globalAnimations.set(mode);
  setAnimationEnv({
    reducedMotion: () => reduced,
    animate: (el, _f, opts) => {
      anims.push({ el, opts });
      return { onfinish: null, oncancel: null, cancel() {} } as unknown as Animation;
    }
  });
}
const copied = () => document.querySelector('.copy-button')?.getAttribute('data-copied') === 'true';
const toasts = () => get(toast) as unknown as { type: string; message: string }[];

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  resetDropAnimationForTests();
  copyText.mockReset();
  copyText.mockResolvedValue(undefined);
  toast.clear();
  anims = [];
  reduced = false;
});
afterEach(() => {
  vi.useRealTimers();
  resetDropAnimationForTests();
  globalAnimations.set(null);
});

describe('CopyButton', () => {
  it('a copy that worked: the tick, with its turn-and-pop, for a moment, then back; a success toast', async () => {
    motion();
    render(CopyButton, { text: 'sudo hops-helper uninstall', what: 'uninstall line' });
    expect(copied()).toBe(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    await waitFor(() => expect(copied()).toBe(true));
    expect(copyText).toHaveBeenCalledWith('sudo hops-helper uninstall');
    expect(toasts().some((t) => t.message === 'Copied the uninstall line')).toBe(true);
    const svg = document.querySelector('.copy-button svg');
    expect(svg).not.toBeNull();
    expect(anims).toHaveLength(1);
    expect(anims[0].el).toBe(svg);
    expect(anims[0].opts.duration).toBe(COPIED_MORPH_MS);
    await vi.advanceTimersByTimeAsync(COPIED_SHOW_MS + 10);
    expect(copied()).toBe(false);
  });

  it('a failed copy: no tick, nothing moves, and the error toast says so', async () => {
    motion();
    copyText.mockRejectedValue(new Error('the browser refused'));
    render(CopyButton, { text: 'x', what: 'update line' });
    await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    await waitFor(() => expect(toasts().some((t) => /^Couldn't copy the update line \(the browser refused\)\. Select it and press (Ctrl|Cmd)\+C\.$/.test(t.message))).toBe(true));
    expect(copied()).toBe(false);
    expect(anims).toEqual([]);
  });

  for (const [why, go] of [['reduced motion', () => { reduced = true; motion('on'); }], ['Animations Off', () => motion('off')]] as const) {
    it(`${why}: the tick still shows, without the turn-and-pop`, async () => {
      go();
      render(CopyButton, { text: 'x', what: 'move line' });
      await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
      await waitFor(() => expect(copied()).toBe(true));
      expect(anims).toEqual([]);
    });
  }

  it('a disabled one copies nothing', async () => {
    render(CopyButton, { text: 'x', what: 'move line', disabled: true });
    expect((screen.getByRole('button', { name: 'Copy' }) as HTMLButtonElement).disabled).toBe(true);
  });
});
