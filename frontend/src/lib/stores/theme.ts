import { writable } from 'svelte/store';
import { browser } from '$app/environment';

export type Theme = 'light' | 'dark' | 'auto';

interface ThemePreset {
  id: string;
  dark: {
    primary: string;
    secondary: string;
    tertiary: string;
    accent: string;
    accentHover: string;
    /** A solid accent for fills that carry text (--accent-solid): >= 4.5:1 with --on-accent, >= 3:1 on the page. */
    accentSolid: string;
    accentSolidHover: string;
    /** --text-secondary when the shared one is under 4.5:1 on this preset's surfaces. */
    textSecondary?: string;
  };
  light: {
    primary: string;
    secondary: string;
    tertiary: string;
    accent: string;
    accentHover: string;
    /** A solid accent for fills that carry text (--accent-solid): >= 4.5:1 with --on-accent, >= 3:1 on the page. */
    accentSolid: string;
    accentSolidHover: string;
    textSecondary?: string;
  };
  gradient?: boolean;
}

const themePresets: Record<string, ThemePreset> = {
  default: {
    id: 'default',
    dark: {
      primary: '#0f172a',
      secondary: '#1e293b',
      tertiary: '#334155',
      accent: '#3b82f6',
      accentHover: '#2563eb',
      accentSolid: '#3b82f6',
      accentSolidHover: '#60a5fa'
    },
    light: {
      primary: '#f8fafc',
      secondary: '#f1f5f9',
      tertiary: '#e2e8f0',
      accent: '#3b82f6',
      accentHover: '#2563eb',
      accentSolid: '#2563eb',
      accentSolidHover: '#1d4ed8'
    }
  },
  metallic: {
    id: 'metallic',
    dark: {
      primary: '#18181b',
      secondary: '#27272a',
      tertiary: '#3f3f46',
      accent: '#a1a1aa',
      accentHover: '#71717a',
      accentSolid: '#a1a1aa',
      accentSolidHover: '#d4d4d8'
    },
    light: {
      primary: '#fafafa',
      secondary: '#f4f4f5',
      tertiary: '#e4e4e7',
      accent: '#71717a',
      accentHover: '#52525b',
      accentSolid: '#71717a',
      accentSolidHover: '#52525b'
    }
  },
  modern: {
    id: 'modern',
    dark: {
      primary: '#111827',
      secondary: '#1f2937',
      tertiary: '#374151',
      accent: '#6366f1',
      accentHover: '#4f46e5',
      accentSolid: '#818cf8',
      accentSolidHover: '#a5b4fc'
    },
    light: {
      primary: '#ffffff',
      secondary: '#f9fafb',
      tertiary: '#f3f4f6',
      accent: '#6366f1',
      accentHover: '#4f46e5',
      accentSolid: '#4f46e5',
      accentSolidHover: '#4338ca'
    }
  },
  subtle: {
    id: 'subtle',
    dark: {
      primary: '#1c1917',
      secondary: '#292524',
      tertiary: '#44403c',
      accent: '#a78bfa',
      accentHover: '#8b5cf6',
      accentSolid: '#a78bfa',
      accentSolidHover: '#c4b5fd'
    },
    light: {
      primary: '#fef7f3',
      secondary: '#fef3f0',
      tertiary: '#fde8e0',
      accent: '#c084fc',
      accentHover: '#a855f7',
      accentSolid: '#9333ea',
      accentSolidHover: '#7e22ce'
    }
  },
  cyberpunk: {
    id: 'cyberpunk',
    dark: {
      primary: '#0a0e1a',
      secondary: '#111827',
      tertiary: '#1e293b',
      accent: '#ec4899',
      accentHover: '#db2777',
      accentSolid: '#ec4899',
      accentSolidHover: '#f472b6'
    },
    light: {
      primary: '#fdf4ff',
      secondary: '#fae8ff',
      tertiary: '#f5d0fe',
      accent: '#d946ef',
      accentHover: '#c026d3',
      accentSolid: '#a21caf',
      accentSolidHover: '#86198f'
    }
  },
  sunset: {
    id: 'sunset',
    gradient: true,
    dark: {
      primary: '#1e1b4b',
      secondary: '#312e81',
      tertiary: '#4c1d95',
      accent: 'linear-gradient(135deg, #f97316 0%, #ec4899 100%)',
      accentHover: 'linear-gradient(135deg, #ea580c 0%, #db2777 100%)',
      accentSolid: '#ec4899',
      accentSolidHover: '#f472b6'
    },
    light: {
      primary: '#fef3c7',
      secondary: '#fde68a',
      tertiary: '#fcd34d',
      accent: 'linear-gradient(135deg, #f97316 0%, #ec4899 100%)',
      accentHover: 'linear-gradient(135deg, #ea580c 0%, #db2777 100%)',
      accentSolid: '#be185d',
      accentSolidHover: '#9d174d'
    }
  },
  ocean: {
    id: 'ocean',
    gradient: true,
    dark: {
      primary: '#0c4a6e',
      secondary: '#075985',
      tertiary: '#0369a1',
      accent: 'linear-gradient(135deg, #06b6d4 0%, #3b82f6 100%)',
      accentHover: 'linear-gradient(135deg, #0891b2 0%, #2563eb 100%)',
      accentSolid: '#22d3ee',
      accentSolidHover: '#67e8f9'
    },
    light: {
      primary: '#e0f2fe',
      secondary: '#bae6fd',
      tertiary: '#7dd3fc',
      accent: 'linear-gradient(135deg, #06b6d4 0%, #3b82f6 100%)',
      accentHover: 'linear-gradient(135deg, #0891b2 0%, #2563eb 100%)',
      accentSolid: '#0e7490',
      accentSolidHover: '#155e75'
    }
  },
  forest: {
    id: 'forest',
    gradient: true,
    dark: {
      primary: '#14532d',
      secondary: '#166534',
      tertiary: '#15803d',
      accent: 'linear-gradient(135deg, #22c55e 0%, #84cc16 100%)',
      accentHover: 'linear-gradient(135deg, #16a34a 0%, #65a30d 100%)',
      accentSolid: '#4ade80',
      accentSolidHover: '#86efac',
      // The shared #dbe4f0 is 3.9:1 on this tertiary green; this is >= 4.5:1 on all three.
      textSecondary: '#f8fafc'
    },
    light: {
      primary: '#f0fdf4',
      secondary: '#dcfce7',
      tertiary: '#bbf7d0',
      accent: 'linear-gradient(135deg, #22c55e 0%, #84cc16 100%)',
      accentHover: 'linear-gradient(135deg, #16a34a 0%, #65a30d 100%)',
      accentSolid: '#15803d',
      accentSolidHover: '#166534'
    }
  }
};

/**
 * Tokens shared by every preset in one mode. Each is checked in
 * theme.test.ts against every preset's page and surface colours:
 *  --on-accent          text/icons on --accent-solid (>= 4.5:1);
 *  --accent-text        accent-coloured link text (>= 4.5:1 on the page and surface);
 *  --color-error-text   error text (>= 4.5:1 on the page and surface, and on their 15 % error tint);
 *  --color-warning-text / --color-success-text  the same for warnings and successes (.alert-*,
 *                       shared/ConnectionNotice: the -text token on a 15 % tint of its fill);
 *  --status-*           the header status dot fills (>= 3:1 on the navbar), --status-glyph on them.
 */
const modeTokens: Record<'light' | 'dark', Record<string, string>> = {
  dark: {
    '--on-accent': '#0f172a',
    '--accent-text': '#bfdbfe',
    '--color-error-text': '#fecaca',
    '--color-warning-text': '#fde68a',
    '--color-success-text': '#bbf7d0',
    '--status-online': '#4ade80',
    '--status-degraded': '#fbbf24',
    '--status-offline': '#fca5a5',
    '--status-checking': '#cbd5e1',
    '--status-glyph': '#0f172a'
  },
  light: {
    '--on-accent': '#ffffff',
    '--accent-text': '#1d4ed8',
    '--color-error-text': '#991b1b',
    '--color-warning-text': '#92400e',
    '--color-success-text': '#166534',
    '--status-online': '#15803d',
    '--status-degraded': '#b45309',
    '--status-offline': '#b91c1c',
    '--status-checking': '#64748b',
    '--status-glyph': '#ffffff'
  }
};

/** The status fills (app.css --color-error/-warning/-success), the same in every preset and mode. */
export const STATUS_FILLS = { error: '#ef4444', warning: '#f59e0b', success: '#10b981' } as const;

/** `a` moved `t` (0–1) of the way towards `b`, as #rrggbb: what color-mix(in srgb, b t, a) gives. */
export function mixColours(a: string, b: string, t: number): string {
  return mix(a, b, t);
}

export const THEME_PRESET_IDS: readonly string[] = Object.keys(themePresets);

/** Text on every button and surface (app.css --text-primary): the same in every preset. */
export const TEXT_PRIMARY = { dark: '#f1f5f9', light: '#0f172a' } as const;

function channels(h: string): number[] {
  return [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
}
function luminance(h: string): number {
  const [r, g, b] = channels(h).map((x) => {
    const v = x / 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
function contrast(a: string, b: string): number {
  const x = luminance(a), y = luminance(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}
/** `a` moved `t` (0–1) of the way towards `b`, as #rrggbb. */
function mix(a: string, b: string, t: number): string {
  const ca = channels(a), cb = channels(b);
  return '#' + ca.map((v, i) => Math.round(v + (cb[i] - v) * t).toString(16).padStart(2, '0')).join('');
}

/**
 * A hovered secondary button's fill: a step from its own fill (--bg-tertiary), never the page or
 * panel colour, with the button text still >= 4.5:1 on it. It steps towards the text colour where that
 * keeps the text readable (most presets), otherwise away from it (Ocean and Forest dark).
 */
export function secondaryHover(tertiary: string, mode: 'light' | 'dark'): string {
  const text = TEXT_PRIMARY[mode];
  const toText = mix(tertiary, text, 0.18);
  if (contrast(text, toText) >= 4.5) return toText;
  return mix(tertiary, mode === 'dark' ? '#000000' : '#ffffff', 0.25);
}

/** The least a disabled control may be dimmed to, and the most (the dimmest preset's 3:1 limit). */
export const DISABLED_OPACITY_FLOOR = 0.45;
export const DISABLED_OPACITY_CEIL = 0.7;

/**
 * A disabled control's opacity in a preset and mode (owner try T6, review fix 3): the LOWEST, from
 * DISABLED_OPACITY_FLOOR in 0.05 steps, at which its text still reads >= 3:1 everywhere it is drawn —
 * the page text on the grey disabled fill (a primary, danger… button), on the bare page, panel and
 * raised surfaces (a secondary button has no fill when disabled), and on the selection bar (its own
 * page-coloured fill over the accent bar). One weak preset no longer holds every other one at 0.7.
 */
export function disabledOpacity(c: { primary: string; secondary: string; tertiary: string; accentSolid: string }, mode: 'light' | 'dark'): number {
  const text = TEXT_PRIMARY[mode];
  for (let o = DISABLED_OPACITY_FLOOR; o < DISABLED_OPACITY_CEIL - 1e-9; o = Math.round((o + 0.05) * 100) / 100) {
    const on = (bg: string) => contrast(mix(bg, text, o), bg) >= 3;
    const bar = contrast(mix(c.accentSolid, text, o), mix(c.accentSolid, c.primary, o)) >= 3;
    if (on(c.tertiary) && on(c.primary) && on(c.secondary) && bar) return o;
  }
  return DISABLED_OPACITY_CEIL;
}

/** The least contrast the page scrollbar's thumb has against its track (the page colour). */
export const SCROLLBAR_THUMB_CONTRAST = 3;

/**
 * The page scrollbar's thumb (--scrollbar-thumb, app.css html scrollbar-color; its track is the page colour
 * --bg-primary): the raised surface colour (--bg-tertiary) stepped towards the page text, 5 % at a time, until
 * it reads >= SCROLLBAR_THUMB_CONTRAST against the page — in every preset and mode (Task 38 review 2, I4).
 */
export function scrollbarThumb(c: { primary: string; tertiary: string }, mode: 'light' | 'dark'): string {
  const text = TEXT_PRIMARY[mode];
  for (let t = 0; t <= 1 + 1e-9; t = Math.round((t + 0.05) * 100) / 100) {
    const thumb = mix(c.tertiary, text, t);
    if (contrast(thumb, c.primary) >= SCROLLBAR_THUMB_CONTRAST) return thumb;
  }
  return text;
}

/** WCAG contrast of two #rrggbb colours (for tests of the derived tokens). */
export function contrastRatio(a: string, b: string): number {
  return contrast(a, b);
}

/** How much of its status fill tints a Settings › Logs warning or error line (app.css .lvl-warn / .lvl-error). */
export const LOG_LINE_TINT = 0.08;

/**
 * Settings › Logs colours: the most vivid warning (amber) and error (red) a preset's surfaces allow.
 * The first candidate, vivid to pale, that reads >= 4.5:1 on the page, the surface and their
 * LOG_LINE_TINT tint of the status fill. The line's icon uses the same colour (>= 3:1 needed).
 */
const LOG_TEXT_CANDIDATES = {
  dark: {
    warning: ['#fbbf24', '#fcd34d', '#fde047', '#fef08a'],
    error: ['#f87171', '#fca5a5', '#ffb4b4', '#ffc2c2', '#fecaca']
  },
  light: {
    warning: ['#b45309', '#92400e', '#854d0e', '#78350f'],
    error: ['#dc2626', '#b91c1c', '#991b1b', '#7f1d1d']
  }
} as const;
function logText(kind: 'warning' | 'error', mode: 'light' | 'dark', page: string, surface: string): string {
  const list = LOG_TEXT_CANDIDATES[mode][kind];
  const fill = STATUS_FILLS[kind];
  const bgs = [page, surface, mix(page, fill, LOG_LINE_TINT), mix(surface, fill, LOG_LINE_TINT)];
  return list.find((col) => bgs.every((bg) => contrast(col, bg) >= 4.5)) ?? list[list.length - 1];
}

/**
 * Settings › Logs DEBUG lines: the plain text colour moved towards the surface just far enough to be
 * visibly dimmer than INFO yet still >= 4.6:1 on the page and the surface (a little over the 4.5 limit).
 */
function logMutedText(mode: 'light' | 'dark', page: string, surface: string): string {
  const text = TEXT_PRIMARY[mode];
  for (let t = 0.3; t < 1; t += 0.02) {
    const col = mix(surface, text, t);
    if (contrast(col, page) >= 4.6 && contrast(col, surface) >= 4.6) return col;
  }
  return text;
}

/** Every CSS custom property a preset sets on <html> in one mode, or null for an unknown preset. */
export function themeTokens(presetId: string, mode: 'light' | 'dark'): Record<string, string> | null {
  const preset = themePresets[presetId];
  if (!preset) return null;
  const c = mode === 'dark' ? preset.dark : preset.light;
  return {
    '--bg-primary': c.primary,
    '--bg-secondary': c.secondary,
    '--bg-tertiary': c.tertiary,
    '--btn-secondary-hover': secondaryHover(c.tertiary, mode),
    '--accent': c.accent,
    '--accent-hover': c.accentHover,
    '--accent-solid': c.accentSolid,
    '--accent-solid-hover': c.accentSolidHover,
    // Always set, so switching presets never leaves another preset's value behind.
    '--text-secondary': c.textSecondary ?? (mode === 'dark' ? '#dbe4f0' : '#334155'),
    '--disabled-opacity': String(disabledOpacity(c, mode)),
    '--scrollbar-thumb': scrollbarThumb(c, mode),
    '--log-warn-text': logText('warning', mode, c.primary, c.secondary),
    '--log-error-text': logText('error', mode, c.primary, c.secondary),
    '--log-muted-text': logMutedText(mode, c.primary, c.secondary),
    ...modeTokens[mode]
  };
}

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
