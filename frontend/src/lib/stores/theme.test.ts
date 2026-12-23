// every theme preset, in light AND dark, carries solid colour
// tokens that pass WCAG contrast — so no button, link, error or status dot is wired to the default
// preset's colours or to a gradient that cannot be a text background.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { THEME_PRESET_IDS, themeTokens, TEXT_PRIMARY, contrastRatio, SCROLLBAR_THUMB_CONTRAST, STATUS_FILLS, mixColours, LOG_LINE_TINT } from './theme';

const hex = (h: string) => {
  expect(h, `${h} is a #rrggbb colour`).toMatch(/^#[0-9a-f]{6}$/i);
  return [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
};
const lum = (h: string) => {
  const [r, g, b] = hex(h).map((x) => {
    const s = x / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const ratio = (a: string, b: string) => {
  const x = lum(a), y = lum(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
};

const modes = ['light', 'dark'] as const;

describe('theme tokens: every preset × light/dark', () => {
  it('covers all eight presets', () => {
    expect([...THEME_PRESET_IDS].sort()).toEqual(
      ['cyberpunk', 'default', 'forest', 'metallic', 'modern', 'ocean', 'subtle', 'sunset']
    );
  });

  for (const id of THEME_PRESET_IDS) {
    for (const mode of modes) {
      describe(`${id} / ${mode}`, () => {
        const t = themeTokens(id, mode)!;
        const page = t['--bg-primary'];
        const surface = t['--bg-secondary'];

        it('--on-accent on --accent-solid (and its hover) is >= 4.5:1', () => {
          expect(ratio(t['--on-accent'], t['--accent-solid'])).toBeGreaterThanOrEqual(4.5);
          expect(ratio(t['--on-accent'], t['--accent-solid-hover'])).toBeGreaterThanOrEqual(4.5);
        });

        it('--accent-solid is >= 3:1 against the page and the surface (navbar, dialogs)', () => {
          expect(ratio(t['--accent-solid'], page)).toBeGreaterThanOrEqual(3);
          expect(ratio(t['--accent-solid'], surface)).toBeGreaterThanOrEqual(3);
        });

        it('accent and error text are >= 4.5:1 on the page and the surface', () => {
          for (const k of ['--accent-text', '--color-error-text']) {
            expect(ratio(t[k], page), `${k} on page`).toBeGreaterThanOrEqual(4.5);
            expect(ratio(t[k], surface), `${k} on surface`).toBeGreaterThanOrEqual(4.5);
          }
        });

        // Fix round 1 (review I4): .alert-* and ConnectionNotice draw the -text token on a 15 % tint of
        // its fill over the page or the surface; it must stay readable there in every preset.
        it('error, warning and success text are >= 4.5:1 on their 15 % tint of the page and the surface', () => {
          for (const [kind, fill] of Object.entries(STATUS_FILLS)) {
            const k = `--color-${kind}-text`;
            for (const [where, bg] of [['page', page], ['surface', surface]] as const) {
              const tint = mixColours(bg, fill, 0.15);
              expect(ratio(t[k], bg), `${k} on ${where}`).toBeGreaterThanOrEqual(4.5);
              expect(ratio(t[k], tint), `${k} on the ${where}'s ${kind} tint`).toBeGreaterThanOrEqual(4.5);
            }
          }
        });

        // Task 127: Settings › Logs draws amber / red text and icons on a faint tint of the status fill.
        it('the log amber and red read >= 4.5:1 (icons need 3:1) on the page, the surface and their line tint', () => {
          for (const [k, fill] of [['--log-warn-text', STATUS_FILLS.warning], ['--log-error-text', STATUS_FILLS.error]] as const) {
            for (const [where, bg] of [['page', page], ['surface', surface]] as const) {
              for (const [what, b] of [['plain', bg], ['tinted', mixColours(bg, fill, LOG_LINE_TINT)]] as const) {
                expect(ratio(t[k], b), `${k} on the ${what} ${where}`).toBeGreaterThanOrEqual(4.5);
              }
            }
          }
        });

        it('the log DEBUG text is >= 4.5:1 on the page and the surface, and dimmer than the plain text', () => {
          expect(ratio(t['--log-muted-text'], page)).toBeGreaterThanOrEqual(4.5);
          expect(ratio(t['--log-muted-text'], surface)).toBeGreaterThanOrEqual(4.5);
          expect(ratio(t['--log-muted-text'], surface)).toBeLessThan(ratio(TEXT_PRIMARY[mode], surface) - 1);
        });

        it('a hovered secondary button keeps its text >= 4.5:1 and is neither the page nor the panel colour', () => {
          const hover = t['--btn-secondary-hover'];
          expect(ratio(TEXT_PRIMARY[mode], t['--bg-tertiary']), 'text on the resting button').toBeGreaterThanOrEqual(4.5);
          expect(ratio(TEXT_PRIMARY[mode], hover), 'text on the hovered button').toBeGreaterThanOrEqual(4.5);
          for (const other of [page, surface, t['--bg-tertiary']]) expect(hover.toLowerCase()).not.toBe(other.toLowerCase());
        });

        it('the status dot fills are >= 3:1 against the navbar, and the glyph >= 3:1 on them', () => {
          for (const k of ['--status-online', '--status-degraded', '--status-offline', '--status-checking']) {
            expect(ratio(t[k], surface), `${k} on navbar`).toBeGreaterThanOrEqual(3);
            expect(ratio(t['--status-glyph'], t[k]), `glyph on ${k}`).toBeGreaterThanOrEqual(3);
          }
        });
      });
    }
  }
});

describe('solid status fills carry white text at >= 4.5:1', () => {
  const app = readFileSync(join(resolve(process.cwd(), 'src'), 'app.css'), 'utf8');
  // Every solid fill app.css defines is checked (a new one included); the ones the buttons use must be there.
  const fills = new Map([...app.matchAll(/(--[a-z]+-solid(?:-hover)?):\s*([^;]+);/gi)].map((m) => [m[1], m[2].trim()]));
  it('the solid fills the buttons use are defined', () => {
    for (const k of ['--success-solid', '--warning-solid', '--warning-solid-hover', '--danger-solid', '--danger-solid-hover']) {
      expect(fills.has(k), `${k} defined in app.css`).toBe(true);
    }
  });
  for (const [k, v] of fills) {
    it(k, () => {
      expect(v, `${k} is a #rrggbb colour`).toMatch(/^#[0-9a-f]{6}$/i);
      expect(ratio('#ffffff', v)).toBeGreaterThanOrEqual(4.5);
    });
  }
});

// The tokens are the only way white-ish text meets the accent: a guard against the patterns the
// review found (colour-mix of a possibly-gradient accent, hard-coded light text colours, white on
// the raw accent).
const SRC = resolve(process.cwd(), 'src');
function styled(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) {
      if (name !== 'test') out.push(...styled(p));
    } else if (/\.(svelte|css)$/.test(name)) out.push(p);
  }
  return out;
}

describe('no colour wired to one preset', () => {
  const files = styled(SRC).map((f) => ({ f: f.slice(SRC.length + 1), text: readFileSync(f, 'utf8') }));

  it('nothing colour-mixes var(--accent) (it is a gradient on three presets)', () => {
    const hits = files.filter(({ text }) => /color-mix\([^;]*var\(--accent(-hover)?\)/.test(text)).map(({ f }) => f);
    expect(hits).toEqual([]);
  });

  it('no fixed #93c5fd / #fca5a5 text colours', () => {
    const hits = files.filter(({ text }) => /color:\s*#(93c5fd|fca5a5)/i.test(text)).map(({ f }) => f);
    expect(hits).toEqual([]);
  });

  it('no rule puts white text on the raw accent', () => {
    const hits: string[] = [];
    for (const { f, text } of files) {
      for (const block of text.match(/\{[^{}]*\}/g) ?? []) {
        const accentFill = /background(-color)?:\s*var\(--accent(-hover)?[,)]/.test(block);
        const white = /(^|[\s;{])color:\s*(white|#fff\b|#ffffff)/i.test(block);
        if (accentFill && white) hits.push(`${f}: ${block.replace(/\s+/g, ' ').slice(0, 80)}`);
      }
    }
    expect(hits).toEqual([]);
  });

  it('no rule puts white text on a raw status colour (--color-error/warning/success/primary)', () => {
    const hits: string[] = [];
    for (const { f, text } of files) {
      for (const block of text.match(/\{[^{}]*\}/g) ?? []) {
        const fill = /background(-color)?:[^;]*var\(--color-(error|warning|success|success-alt|primary)[,)]/.test(block);
        const white = /(^|[\s;{])color:\s*(white|#fff\b|#ffffff)/i.test(block);
        if (fill && white) hits.push(`${f}: ${block.replace(/\s+/g, ' ').slice(0, 80)}`);
      }
    }
    expect(hits).toEqual([]);
  });

  it('secondary hover uses the per-preset token, and app.css starts with the default preset values', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app.match(/\.btn-secondary:hover:where\(:not\(:disabled\):not\(\[aria-disabled=\"true\"\]\)\) \{[^}]*\}/)![0]).toContain('background: var(--btn-secondary-hover)');
    const values = [...app.matchAll(/--btn-secondary-hover: (#[0-9a-f]{6});/gi)].map((m) => m[1]);
    expect(values).toEqual([themeTokens('default', 'dark')!['--btn-secondary-hover'], themeTokens('default', 'light')!['--btn-secondary-hover']]);
  });

  it('section titles use the accent text token, not the raw accent', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    expect(app.match(/\.section-title \{[^}]*\}/)![0]).toContain('color: var(--accent-text)');
  });

  it('the bare button and .btn-primary use the solid accent tokens', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    const bare = app.match(/\nbutton \{[^}]*\}/)![0];
    expect(bare).toContain('background: var(--accent-solid)');
    expect(bare).toContain('color: var(--on-accent)');
    const primary = app.match(/\.btn-primary \{[^}]*\}/)![0];
    expect(primary).toContain('var(--accent-solid)');
    expect(primary).toContain('var(--on-accent)');
    // Button draws app.css's classes and keeps no copy of its own (rulebook 15).
    expect(readFileSync(join(SRC, 'lib/components/shared/Button.svelte'), 'utf8')).not.toMatch(/\.btn-(primary|secondary|danger|warning) \{/);
  });
});

// Task 38 review 2 (I4) and Batch 5 A8i: the scrollbars' thumb (app.css scrollbar-color) is >= 3:1 on every
// surface a scrollbar is drawn on in every preset and mode, and app.css starts with the default preset's values.
describe('the scrollbar thumb', () => {
  it('reads >= 3:1 on the page, a dialog and a raised surface in every preset, light and dark', () => {
    const weak: string[] = [];
    for (const id of THEME_PRESET_IDS) for (const mode of ['dark', 'light'] as const) {
      const t = themeTokens(id, mode)!;
      for (const on of ['--bg-primary', '--bg-secondary', '--bg-tertiary'] as const) {
        const r = contrastRatio(t['--scrollbar-thumb'], t[on]);
        if (!(r >= SCROLLBAR_THUMB_CONTRAST)) weak.push(`${id} ${mode}: ${t['--scrollbar-thumb']} on ${on} ${t[on]} ${r.toFixed(2)}:1`);
      }
    }
    expect(weak).toEqual([]);
  });
  it('app.css uses it for the page and for everything that scrolls in it, with the default preset values', () => {
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    const html = app.match(/\nhtml \{[^}]*\}/)![0];
    expect(html).toContain('scrollbar-color: var(--scrollbar-thumb) var(--bg-primary)');
    // html has no background of its own (it would hide the dashboard backgrounds, review 2 C1).
    expect(html).not.toMatch(/background/);
    // Everything inside the page inherits it, on its own surface (a dialog, a menu, a list): never the browser's
    // white bar on a dark theme (owner, 2026-12-23).
    expect(app.match(/\nbody \{[^}]*\}/)![0]).toContain('scrollbar-color: var(--scrollbar-thumb) transparent');
    const values = [...app.matchAll(/--scrollbar-thumb: (#[0-9a-f]{6});/gi)].map((m) => m[1]);
    expect(values).toEqual([themeTokens('default', 'dark')!['--scrollbar-thumb'], themeTokens('default', 'light')!['--scrollbar-thumb']]);
  });
});

// scrollbar-color inherits, and any value but auto turns off the ::-webkit-scrollbar rules of the element that has it:
// one that draws its own scrollbar (the ticked row's 4 px one, the Settings menu's) says auto (Task 38 review 2, I1).
describe('a scroller with a scrollbar of its own', () => {
  it('says scrollbar-color: auto, so its own rules still draw it', () => {
    const own: string[] = [];
    const missing: string[] = [];
    for (const f of readdirSync(SRC, { recursive: true, encoding: 'utf8' }).filter((f) => f.endsWith('.svelte') || f.endsWith('.css'))) {
      const css = readFileSync(join(SRC, f), 'utf8');
      for (const sel of new Set([...css.matchAll(/^\s*(\S[^{\n]*)::-webkit-scrollbar-thumb \{/gm)].map((m) => m[1]))) {
        own.push(`${f} ${sel}`);
        const start = css.search(new RegExp(`\\n\\s*${sel.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} \\{`));
        const rule = start < 0 ? '' : css.slice(start, css.indexOf('}', start));
        if (!/scrollbar-color: auto;/.test(rule)) missing.push(`${f} ${sel}`);
      }
    }
    expect(own.length, 'the ticked row and the Settings menu, at least').toBeGreaterThanOrEqual(2);
    expect(missing).toEqual([]);
  });
});

describe('app.css log colours match the default preset', () => {
  const css = readFileSync(resolve(__dirname, '../../app.css'), 'utf8');
  for (const mode of modes) {
    it(`${mode}: --log-warn-text and --log-error-text`, () => {
      const t = themeTokens('default', mode)!;
      const block = mode === 'dark' ? css.slice(0, css.indexOf('[data-theme="light"] {')) : css.slice(css.indexOf('[data-theme="light"] {'));
      for (const k of ['--log-warn-text', '--log-error-text', '--log-muted-text']) {
        expect(block.match(new RegExp(`${k}: (#[0-9a-f]{6})`, 'i'))?.[1]).toBe(t[k]);
      }
    });
  }
});
