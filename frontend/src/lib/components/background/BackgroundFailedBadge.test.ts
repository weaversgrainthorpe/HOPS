// The mark for a background picture that couldn't be loaded: one pop-up on hover, never the browser's as well as HOPS's.
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, render } from '@testing-library/svelte';
import BackgroundFailedBadge from './BackgroundFailedBadge.svelte';
import { failedBackgroundPictures } from '#lib/stores/backgroundErrors.ts';
import type { Background } from '#lib/types/index.ts';

const PICTURE = 'yours:missing.jpg';
const background: Background = { kind: 'picture', picture: PICTURE };
const badge = (props: { placement: 'inline' | 'corner'; reveal?: boolean }) => {
  failedBackgroundPictures.set([PICTURE]);
  const { container } = render(BackgroundFailedBadge, { background, editing: true, level: 'folder', ...props });
  return container.querySelector<HTMLElement>('[data-bg-failed="folder"]')!;
};

afterEach(() => {
  cleanup();
  failedBackgroundPictures.set([]);
});

describe('BackgroundFailedBadge (Task 9.25, R25-8)', () => {
  it("in an open folder's bar, where HOPS's own note shows its words, it has no browser pop-up", () => {
    const el = badge({ placement: 'inline', reveal: true });
    expect(el.textContent).toContain("couldn't be loaded");
    expect(el.hasAttribute('title')).toBe(false);
  });
  it.each([{ placement: 'inline' as const }, { placement: 'corner' as const, reveal: true }])('with no note of its own it keeps the browser pop-up: %o', (p) => {
    const el = badge(p);
    expect(el.getAttribute('title')).toBe(el.textContent);
  });
});
