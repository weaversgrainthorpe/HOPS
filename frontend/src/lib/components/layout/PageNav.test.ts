import { describe, it, expect, vi } from 'vitest';
import { render, fireEvent, within } from '@testing-library/svelte';
import PageNav from './PageNav.svelte';
import { PAGE_BAR_NAV, innerNavMetrics } from '#lib/layout/pageNav.ts';

function draw(page: number, pages: number, extra: Record<string, unknown> = {}) {
  const go = vi.fn();
  const r = render(PageNav, { props: { page, pages, name: 'Services', go, metrics: PAGE_BAR_NAV, variant: 'bar', ...extra } });
  const nav = r.container.querySelector('nav') as HTMLElement;
  /** What it shows, as read: « ‹ … 4 [5] 6 … › » */
  const reads = () =>
    Array.from(nav.querySelectorAll('button, .nav-gap'))
      .map((e) => (e.getAttribute('aria-current') === 'page' ? `[${e.textContent}]` : e.textContent))
      .join(' ');
  return { ...r, nav, go, reads };
}

describe('PageNav: « ‹ … x y z … › »', () => {
  it('a middle page: everything, the current page marked; "Page x of n" describes the nav', () => {
    const { nav, reads } = draw(4, 10);
    expect(reads()).toBe('« ‹ … 4 [5] 6 … › »');
    expect(nav.getAttribute('aria-label')).toBe('Services pages');
    const desc = document.getElementById(nav.getAttribute('aria-describedby')!)!;
    expect(desc.textContent).toBe('Page 5 of 10');
    expect(within(nav).getByRole('button', { name: 'Page 5' }).classList.contains('current')).toBe(true);
    for (const g of Array.from(nav.querySelectorAll('.nav-gap'))) expect(g.getAttribute('aria-hidden')).toBe('true');
  });
  it('the first page: no « ‹ or left …', () => {
    expect(draw(0, 10).reads()).toBe('[1] 2 3 … › »');
  });
  it('the last page: no › » or right …', () => {
    expect(draw(9, 10).reads()).toBe('« ‹ … 8 9 [10]');
  });
  it('each button goes where it says; ‹ and › keep data-page-bar', async () => {
    const { nav, go } = draw(4, 10);
    const b = (n: string) => within(nav).getByRole('button', { name: n });
    for (const [n, to] of [['First page', 0], ['Previous page', 3], ['Page 6', 5], ['Next page', 5], ['Last page', 9]] as const) {
      await fireEvent.click(b(n));
      expect(go.mock.lastCall![1], n).toBe(to);
    }
    expect(b('Previous page').getAttribute('data-page-bar')).toBe('prev');
    expect(b('Next page').getAttribute('data-page-bar')).toBe('next');
    expect(b('First page').hasAttribute('data-page-bar')).toBe(false);
  });
  it('a drag holding over an arrow shows it', () => {
    const { nav } = draw(4, 10, { holding: (to: number) => to === 5 });
    expect(within(nav).getByRole('button', { name: 'Next page' }).classList.contains('holding')).toBe(true);
    expect(within(nav).getByRole('button', { name: 'Previous page' }).classList.contains('holding')).toBe(false);
  });
  it('a narrow bar drops the …s, then « », then the other numbers; ‹ current › always stays', () => {
    const m = innerNavMetrics(20);
    expect(draw(4, 10, { variant: 'inline', metrics: m, budgetPx: 7 * 24 }).reads()).toBe('« ‹ 4 [5] 6 › »');
    expect(draw(4, 10, { variant: 'inline', metrics: m, budgetPx: 5 * 24 }).reads()).toBe('‹ 4 [5] 6 ›');
    expect(draw(4, 10, { variant: 'inline', metrics: m, budgetPx: 3 * 24 }).reads()).toBe('‹ [5] ›');
    expect(draw(4, 10, { variant: 'inline', metrics: m, budgetPx: 0 }).reads()).toBe('‹ [5] ›');
  });
  it('passes its data- hooks on (the drag reads data-folder-id / data-folder-page)', () => {
    const { nav } = draw(1, 3, { variant: 'inline', metrics: innerNavMetrics(20), 'data-folder-id': 'f', 'data-folder-page': 1 });
    expect(nav.classList.contains('inplace-pages')).toBe(true);
    expect(nav.getAttribute('data-folder-id')).toBe('f');
    expect(nav.getAttribute('data-folder-page')).toBe('1');
  });
  it('nothing moves between pages: an absent « ‹ / › » or … is a hidden spacer (not focusable, aria-hidden) in its slot', () => {
    const slots = (pg: number) => {
      const { nav, unmount } = draw(pg, 10);
      const out = Array.from(nav.children).filter((c) => !c.classList.contains('sr-only')).map((c) => (c.tagName === 'BUTTON' ? (c.classList.contains('page-num') ? 'n' : c.getAttribute('data-nav')) : c.getAttribute('data-nav-spacer') ?? 'gap'));
      const spacers = Array.from(nav.querySelectorAll('.nav-spacer'));
      for (const sp of spacers) {
        expect(sp.getAttribute('aria-hidden')).toBe('true');
        expect(sp.tagName).toBe('SPAN');
        expect(sp.hasAttribute('data-page-bar')).toBe(false);
      }
      unmount();
      return { kinds: out.map((k) => (['first', 'prev', 'next', 'last'].includes(k!) ? 'arrow' : k === 'gap-left' || k === 'gap-right' || k === 'gap' ? 'gap' : k)), spacers: spacers.length };
    };
    const first = slots(0), mid = slots(4), last = slots(9);
    expect(first.kinds).toEqual(mid.kinds);
    expect(last.kinds).toEqual(mid.kinds);
    expect(first.spacers).toBe(3); // « ‹ and the left …
    expect(mid.spacers).toBe(0);
    expect(last.spacers).toBe(3); // the right … › »
  });
  it('a page bar too narrow for ‹ current › at 28 px draws 24 px buttons (compact), on every page', () => {
    for (const pg of [0, 4, 9]) {
      const { nav, unmount } = draw(pg, 10, { budgetPx: 80 });
      expect(nav.classList.contains('compact'), `page ${pg + 1}`).toBe(true);
      unmount();
    }
    const { nav } = draw(4, 10, { budgetPx: 400 });
    expect(nav.classList.contains('compact')).toBe(false);
  });
});
