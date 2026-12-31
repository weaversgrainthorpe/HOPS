// The mark for a background picture that couldn't be loaded: one pop-up on hover, never the browser's as well as HOPS's.
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render } from '@testing-library/svelte';
import BackgroundFailedBadge from './BackgroundFailedBadge.svelte';
import { failedBackgroundPictures } from '#lib/stores/backgroundErrors.ts';
import { hoverCardState, resetHoverCard } from '#lib/utils/hoverCard.ts';
import { get } from 'svelte/store';
import type { Background } from '#lib/types/index.ts';

const PICTURE = 'yours:missing.jpg';
const background: Background = { kind: 'picture', picture: PICTURE };
const badge = (props: { placement: 'inline' | 'corner' | 'inside'; reveal?: boolean }) => {
  failedBackgroundPictures.set([PICTURE]);
  const { container } = render(BackgroundFailedBadge, { background, editing: true, level: 'folder', ...props });
  return container.querySelector<HTMLElement>('[data-bg-failed="folder"]')!;
};

afterEach(() => {
  cleanup();
  resetHoverCard();
  failedBackgroundPictures.set([]);
});

describe('BackgroundFailedBadge (Task 9.25, R25-8)', () => {
  it("in an open folder's bar, where HOPS's own note shows its words, it has no browser pop-up", () => {
    const el = badge({ placement: 'inline', reveal: true });
    expect(el.textContent).toContain("couldn't be loaded");
    expect(el.hasAttribute('title')).toBe(false);
  });
  it('in the editing bar, with no note of its own, it keeps the browser pop-up', () => {
    const el = badge({ placement: 'inline' });
    expect(el.getAttribute('title')).toBe(el.textContent);
  });

  // F8: a closed folder is too narrow for the words, so its mark opens them.
  describe.each(['corner', 'inside'] as const)('on a closed folder (%s)', (placement) => {
    const WORDS = "Background couldn't be loaded. To choose another, right-click the folder, choose its Edit…, then click Background…";
    const pop = () => document.querySelector('[data-reveal-note]');

    it('a press opens its whole words, and it is a button named by them, with no browser pop-up', async () => {
      const el = badge({ placement });
      expect(el.hasAttribute('title')).toBe(false);
      expect(el.getAttribute('role')).toBe('button');
      expect(el.getAttribute('aria-label')).toBe(WORDS);
      await fireEvent.click(el);
      expect(pop()?.textContent).toBe(WORDS);
    });

    it('the keyboard reaches it: focus shows the words, Enter opens them in place of that pop-up, never both', async () => {
      const el = badge({ placement });
      expect(el.tabIndex).toBe(0);
      await fireEvent.keyDown(document.body, { key: 'Tab' });
      await fireEvent.focusIn(el);
      expect(get(hoverCardState)?.content.name).toBe(WORDS);
      await fireEvent.keyDown(el, { key: 'Enter' });
      expect(pop()?.textContent).toBe(WORDS);
      expect(get(hoverCardState)).toBeNull();
      await fireEvent.focusIn(el);
      expect(get(hoverCardState)).toBeNull();
    });

    it('a press on it still reaches the folder, so it still drags', async () => {
      const el = badge({ placement });
      let down = 0;
      el.parentElement!.addEventListener('pointerdown', () => down++);
      await fireEvent.pointerDown(el);
      expect(down).toBe(1);
    });
  });
});
