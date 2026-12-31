// Theme settings previews as you click (owner, 2026-11-17): each mode or preset clicked is painted on the page
// at once; Cancel, Escape, ×, a click outside and leaving the page put back exactly what was there; Save keeps
// it; the stored theme changes only on Save.
import { describe, it, expect, beforeEach, onTestFinished, vi } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';
import { confirmModalState, closeConfirmModal } from '#lib/stores/confirmModal.ts';
import { loadRecent, recordTileOpen, setRecentOn } from '#lib/utils/recentTiles.ts';
vi.mock('@iconify/svelte', async () => ({ default: (await import('../../../test/mocks/IconStub.svelte')).default }));
import ThemePickerModal from './ThemePickerModal.svelte';
import { theme, applyThemePreset, contrastRatio, themeTokens } from '#lib/stores/theme.ts';
import { themePresets } from '#lib/stores/themeColours.ts';

const root = () => document.documentElement;
const bg = () => root().style.getPropertyValue('--bg-primary');

/** What the page shows now, as the checks compare it. */
const shown = () => ({ theme: root().getAttribute('data-theme'), gradient: root().getAttribute('data-gradient-theme'), bg: bg(), accent: root().style.getPropertyValue('--accent-solid') });

beforeEach(() => {
  cleanup();
  localStorage.setItem('hops_theme', 'dark');
  localStorage.setItem('hops_theme_preset', 'default');
  theme.set('dark');
  root().setAttribute('data-theme', 'dark');
  applyThemePreset('default', 'dark');
});

function open() {
  const onClose = vi.fn();
  const r = render(ThemePickerModal, { onClose });
  return { onClose, ...r };
}

const stored = () => ({ mode: localStorage.getItem('hops_theme'), preset: localStorage.getItem('hops_theme_preset'), store: get(theme) });

describe('Theme settings: preview as you click', () => {
  it('a mode or preset clicked shows on the page at once; nothing is stored until Save', async () => {
    open();
    const before = stored();
    await fireEvent.click(screen.getByRole('radio', { name: /Light/ }));
    expect(root().getAttribute('data-theme')).toBe('light');
    expect(bg()).toBe(themeTokens('default', 'light')!['--bg-primary']);
    await fireEvent.click(screen.getByRole('radio', { name: /Ocean/ }));
    expect(bg()).toBe(themeTokens('ocean', 'light')!['--bg-primary']);
    expect(root().getAttribute('data-gradient-theme')).toBe('true');
    expect(stored()).toEqual(before);
  });

  it('Save keeps the choice and stores it', async () => {
    const { onClose } = open();
    await fireEvent.click(screen.getByRole('radio', { name: /Light/ }));
    await fireEvent.click(screen.getByRole('radio', { name: /Modern/ }));
    await fireEvent.click(screen.getByRole('button', { name: /Save/ }));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(stored()).toEqual({ mode: 'light', preset: 'modern', store: 'light' });
    expect(root().getAttribute('data-theme')).toBe('light');
    expect(bg()).toBe(themeTokens('modern', 'light')!['--bg-primary']);
  });

  const closers: [string, () => Promise<void>][] = [
    ['Cancel', () => fireEvent.click(screen.getByRole('button', { name: /Cancel/ })).then(() => undefined)],
    ['×', () => fireEvent.click(screen.getByRole('button', { name: 'Close' })).then(() => undefined)],
    ['Escape', () => fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' }).then(() => undefined)],
    ['a click outside', () => fireEvent.click(document.querySelector('.modal-backdrop')!).then(() => undefined)]
  ];
  for (const [how, close] of closers) {
    it(`${how} puts back exactly what was there, and stores nothing`, async () => {
      // Something else's look in force (as a per-dashboard theme would be): put back as it was, not re-derived.
      root().style.setProperty('--bg-primary', '#123456');
      const before = shown();
      const kept = stored();
      const { onClose } = open();
      await fireEvent.click(screen.getByRole('radio', { name: /Light/ }));
      await fireEvent.click(screen.getByRole('radio', { name: /Sunset/ }));
      expect(shown()).not.toEqual(before);
      await close();
      expect(onClose).toHaveBeenCalledTimes(1);
      expect(shown()).toEqual(before);
      expect(stored()).toEqual(kept);
    });
  }

  it('leaving the page with it open (it is unmounted) puts the page back', async () => {
    const before = shown();
    const { unmount } = open();
    await fireEvent.click(screen.getByRole('radio', { name: /Cyberpunk/ }));
    expect(shown()).not.toEqual(before);
    unmount();
    await tick();
    expect(shown()).toEqual(before);
  });

  it('after Save, closing it never puts the old theme back', async () => {
    const { unmount } = open();
    await fireEvent.click(screen.getByRole('radio', { name: /Forest/ }));
    await fireEvent.click(screen.getByRole('button', { name: /Save/ }));
    unmount();
    expect(bg()).toBe(themeTokens('forest', 'dark')!['--bg-primary']);
    expect(localStorage.getItem('hops_theme_preset')).toBe('forest');
  });
});

// Each preset's strip is a picture of the theme: the colours the page gets, in the light or dark it will be shown in.
describe('Theme settings: the colour strips', () => {
  const strip = (name: string) => {
    const card = [...document.querySelectorAll('.preset-card')].find((c) => c.querySelector('.preset-name')?.textContent?.trim() === name)!;
    return [...card.querySelectorAll<HTMLElement>('.preview-color')].map((e) => e.style.background || e.style.backgroundColor);
  };
  const css = (colour: string) => {
    const e = document.createElement('i');
    e.style.background = colour;
    return e.style.background;
  };
  const NAMES = { default: 'Default', metallic: 'Metallic', modern: 'Modern', subtle: 'Subtle', cyberpunk: 'Cyberpunk', sunset: 'Sunset', ocean: 'Ocean', forest: 'Forest' };
  function expectStrips(mode: 'light' | 'dark') {
    // Every preset HOPS has is offered, once.
    expect(Object.keys(themePresets)).toEqual(Object.keys(NAMES));
    expect(document.querySelectorAll('.preset-card')).toHaveLength(Object.keys(NAMES).length);
    for (const [id, name] of Object.entries(NAMES)) {
      const p = themePresets[id];
      const c = p[mode];
      expect(strip(name), `${name}, ${mode}`).toEqual((p.gradient ? [c.accent] : [c.primary, c.secondary, c.accent]).map(css));
    }
  }

  for (const mode of ['dark', 'light'] as const) {
    it(`${mode}: every strip shows the preset's own colours`, async () => {
      open();
      await fireEvent.click(screen.getByRole('radio', { name: mode === 'dark' ? /^Dark/ : /^Light/ }));
      expectStrips(mode);
    });
  }

  for (const computer of ['light', 'dark'] as const) {
    it(`Auto on a computer set to ${computer}: the ${computer} colours`, async () => {
      const real = window.matchMedia;
      onTestFinished(() => void (window.matchMedia = real));
      window.matchMedia = ((q: string) => ({ ...real(q), matches: computer === 'dark' && q === '(prefers-color-scheme: dark)' })) as typeof window.matchMedia;
      open();
      await fireEvent.click(screen.getByRole('radio', { name: /^Auto/ }));
      expect(root().getAttribute('data-theme')).toBe(computer);
      expectStrips(computer);
    });
  }
});

// F10: the tick lay half on the colour strip, where some presets' own colours hid it.
describe('Theme settings: the tick on the chosen preset', () => {
  it('is beside the name, on the card itself, and 3 to 1 there in all 16', async () => {
    open();
    let seen = 0;
    for (const mode of ['light', 'dark'] as const) {
      await fireEvent.click(screen.getByRole('radio', { name: mode === 'dark' ? /^Dark/ : /^Light/ }));
      for (const id of Object.keys(themePresets)) {
        await fireEvent.click(document.querySelectorAll<HTMLElement>('.preset-card')[Object.keys(themePresets).indexOf(id)]);
        const ticks = document.querySelectorAll('.preset-card [data-icon-stub="mdi:check-circle-outline"]');
        expect(ticks, `${id}, ${mode}`).toHaveLength(1);
        expect(ticks[0].closest('.preset-card.selected .preset-name'), `${id}, ${mode}`).not.toBeNull();
        const t = themeTokens(id, mode)!;
        expect(contrastRatio(t['--accent-text'], t['--bg-tertiary']), `${id}, ${mode}`).toBeGreaterThanOrEqual(3);
        seen++;
      }
    }
    expect(seen).toBe(16);
  });
});

// As in every other set of choices in HOPS (the browser's own radio buttons): an arrow key moves the focus with the
// choice, so Enter or Space keeps what was just chosen.
describe('Theme settings: the arrow keys', () => {
  const radio = (name: RegExp) => screen.getByRole('radio', { name });
  for (const [what, from, key, to] of [
    ['Brightness mode', /^Dark/, 'ArrowDown', /^Light/],
    ['Brightness mode, round the end', /^Dark/, 'ArrowUp', /^Auto/],
    ['Theme preset', /^Default/, 'ArrowRight', /^Metallic/],
    ['Theme preset, to the last', /^Default/, 'End', /^Forest/]
  ] as const) {
    it(`${what}: ${key} moves the focus to the one it chooses`, async () => {
      open();
      radio(from).focus();
      await fireEvent.keyDown(radio(from), { key });
      expect(radio(to).getAttribute('aria-checked')).toBe('true');
      expect(document.activeElement).toBe(radio(to));
      // Enter presses the button that has the focus: the choice stays.
      await fireEvent.click(document.activeElement!);
      expect(radio(to).getAttribute('aria-checked')).toBe('true');
    });
  }
});

describe('Theme settings: Clear history', () => {
  it('asks first (Cancel of the dialog can\'t bring the history back), and Cancel keeps it', async () => {
    setRecentOn(true);
    recordTileOpen('d', 'a');
    open();
    await fireEvent.click(screen.getByRole('button', { name: 'Clear history' }));
    expect(get(confirmModalState).options?.title).toBe('Clear the Recently used history?');
    closeConfirmModal(false);
    await tick();
    expect(loadRecent('d')).toHaveLength(1);
    await fireEvent.click(screen.getByRole('button', { name: 'Clear history' }));
    closeConfirmModal(true);
    await vi.waitFor(() => expect(loadRecent('d')).toHaveLength(0));
  });
});
