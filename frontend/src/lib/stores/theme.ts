import { writable } from 'svelte/store';
import { browser } from '$app/environment';

export type Theme = 'light' | 'dark' | 'auto';

import {
  themePresets,
  themeTokens,
  STATUS_FILLS,
  mixColours,
  THEME_PRESET_IDS,
  TEXT_PRIMARY,
  secondaryHover,
  DISABLED_OPACITY_FLOOR,
  DISABLED_OPACITY_CEIL,
  disabledOpacity,
  SCROLLBAR_THUMB_CONTRAST,
  scrollbarThumb,
  contrastRatio,
  LOG_LINE_TINT
} from './themeColours';

// Everything theme.ts has always offered, so its importers are unchanged.
export {
  themeTokens,
  STATUS_FILLS,
  mixColours,
  THEME_PRESET_IDS,
  TEXT_PRIMARY,
  secondaryHover,
  DISABLED_OPACITY_FLOOR,
  DISABLED_OPACITY_CEIL,
  disabledOpacity,
  SCROLLBAR_THUMB_CONTRAST,
  scrollbarThumb,
  contrastRatio,
  LOG_LINE_TINT
};

/** HOPS's dark brand blue: the default preset's dark secondary background (the --bg-secondary token). */
export const HOPS_DARK_BLUE = themePresets.default.dark.secondary;

// Get initial theme from localStorage or default to 'dark'
const getInitialTheme = (): Theme => {
  if (!browser) return 'dark';
  const stored = localStorage.getItem('hops_theme');
  return (stored as Theme) || 'dark';
};

export const theme = writable<Theme>(getInitialTheme());

// Subscribe to theme changes and update DOM
if (browser) {
  theme.subscribe(($theme) => {
    localStorage.setItem('hops_theme', $theme);
    applyTheme($theme);
  });
}

function applyTheme(t: Theme) {
  if (!browser) return;

  const root = document.documentElement;

  if (t === 'auto') {
    // Use system preference
    const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
    root.setAttribute('data-theme', prefersDark ? 'dark' : 'light');
  } else {
    root.setAttribute('data-theme', t);
  }

  // Reapply the current preset when theme mode changes
  const savedPreset = localStorage.getItem('hops_theme_preset') || 'default';
  applyThemePreset(savedPreset, getEffectiveMode(t));
}

function getEffectiveMode(t: Theme): 'light' | 'dark' {
  if (t === 'auto') {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }
  return t as 'light' | 'dark';
}

/**
 * Paints a preset on the page. Save (and every page load) stores it as this browser's preset; Theme
 * settings' preview passes `{ store: false }`, the same path without touching the stored choice.
 */
export function applyThemePreset(presetId: string, mode: 'light' | 'dark', opts: { store?: boolean } = {}) {
  if (!browser) return;

  const preset = themePresets[presetId];
  if (!preset) return;

  const tokens = themeTokens(presetId, mode)!;
  const root = document.documentElement;
  for (const [k, v] of Object.entries(tokens)) root.style.setProperty(k, v);
  if (preset.gradient) root.setAttribute('data-gradient-theme', 'true');
  else root.removeAttribute('data-gradient-theme');

  if (opts.store !== false) localStorage.setItem('hops_theme_preset', presetId);
}

/** The stored preset ('default' when none is stored). */
export function storedThemePreset(): string {
  if (!browser) return 'default';
  return localStorage.getItem('hops_theme_preset') || 'default';
}

/** Exactly what the page's theme is at one moment: <html>'s mode, gradient flag and every preset token. */
export interface ThemeSnapshot {
  theme: string | null;
  gradient: string | null;
  props: Record<string, string>;
}

const TOKEN_NAMES = Object.keys(themeTokens('default', 'dark')!);

/** What the page shows now (Theme settings takes this when it opens, so closing puts it back exactly). */
export function snapshotTheme(): ThemeSnapshot {
  const root = document.documentElement;
  const props: Record<string, string> = {};
  for (const k of TOKEN_NAMES) props[k] = root.style.getPropertyValue(k);
  return { theme: root.getAttribute('data-theme'), gradient: root.getAttribute('data-gradient-theme'), props };
}

/** Puts back a snapshot: the mode, the gradient flag and each token (one that was unset is unset again). */
export function restoreTheme(snap: ThemeSnapshot): void {
  if (!browser) return;
  const root = document.documentElement;
  const attr = (name: string, v: string | null) => (v === null ? root.removeAttribute(name) : root.setAttribute(name, v));
  attr('data-theme', snap.theme);
  attr('data-gradient-theme', snap.gradient);
  for (const [k, v] of Object.entries(snap.props)) {
    if (v) root.style.setProperty(k, v);
    else root.style.removeProperty(k);
  }
}

/**
 * Shows a mode and preset on the page while Theme settings is open, without storing either: the stored
 * theme changes only on Save. The same painting as Save (applyThemePreset).
 */
export function previewTheme(mode: Theme, presetId: string): void {
  if (!browser) return;
  const eff = getEffectiveMode(mode);
  document.documentElement.setAttribute('data-theme', eff);
  applyThemePreset(presetId, eff, { store: false });
}

export function toggleTheme() {
  theme.update(($theme) => {
    if ($theme === 'dark') return 'light';
    if ($theme === 'light') return 'auto';
    return 'dark';
  });
}

export function setTheme(t: Theme) {
  theme.set(t);
}

// Initialize theme on app load
if (browser) {
  const initialTheme = getInitialTheme();
  const savedPreset = localStorage.getItem('hops_theme_preset') || 'default';

  applyTheme(initialTheme);
  applyThemePreset(savedPreset, getEffectiveMode(initialTheme));

  // Listen for system theme changes when in auto mode.
  // Store reference to the query and handler so it can be cleaned up if needed.
  const darkModeQuery = window.matchMedia('(prefers-color-scheme: dark)');
  const handleSystemThemeChange = () => {
    theme.update(($theme) => {
      if ($theme === 'auto') {
        applyTheme('auto');
      }
      return $theme;
    });
  };
  darkModeQuery.addEventListener('change', handleSystemThemeChange);

  // Cleanup on HMR dispose (prevents listener accumulation during development)
  if (import.meta.hot) {
    import.meta.hot.dispose(() => {
      darkModeQuery.removeEventListener('change', handleSystemThemeChange);
    });
  }
}
