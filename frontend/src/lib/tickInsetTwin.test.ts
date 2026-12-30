// Task 134 review: the e2e specs' tick inset (tests/prerelease/tickInset.ts) and the tick box's room in a folder bar
// (app.css --tick-room) are twins of handleFit's; these keep them equal.
import { describe, it, expect } from 'vitest';
import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { tickInset, TICK_ROOM_PX, TICK_BADGE_PX } from '#lib/editor/handleFit.ts';
import { tickInsetPx } from '../../../tests/prerelease/tickInset';
import { guardCoverage } from '../../test-support/guardCoverage';

describe('tick box twins', () => {
  it('the e2e specs\' tickInsetPx is handleFit.tickInset at every size (corners of 12 px or less)', () => {
    for (let w = 1; w <= 600; w++) for (const h of [w, Math.round(w * 0.6), Math.round(w * 1.5)]) {
      expect(tickInsetPx(w, h), `${w}×${h}`).toBe(tickInset(w, h));
      expect(tickInsetPx(w, h), `${w}×${h}, a 12 px corner`).toBe(tickInset(w, h, 12));
    }
    expect(tickInsetPx(0, 0)).toBe(tickInset(0, 0));
  });
  it('app.css --tick-room is TICK_ROOM_PX: the badge\'s largest inset, its size and a 2 px gap', () => {
    const css = readFileSync(resolve(process.cwd(), 'src/app.css'), 'utf8');
    const m = css.match(/--tick-room:\s*(\d+)px;/);
    expect(m, '--tick-room in app.css').not.toBeNull();
    expect(Number(m![1])).toBe(TICK_ROOM_PX);
    expect(TICK_ROOM_PX).toBe(tickInset(600, 600) + TICK_BADGE_PX + 2);
  });
});

// Task 137 (owner 2026-11-23: "consistent everywhere except on tabs"): a tab's tick box sits inside its top-left corner
// by the same rule, tickInset for the tab's size and corner, drawn by a CSS twin (Dashboard.svelte --tab-tick-inset);
// its icon and name start after --tick-room, as a folder bar's.
describe('a tab\'s tick box (Task 137)', () => {
  const dash = readFileSync(resolve(process.cwd(), 'src/lib/components/Dashboard.svelte'), 'utf8');
  const ruleOf = (selector: string) => {
    const at = dash.indexOf(`\n  ${selector} {\n`);
    expect(at, `${selector} rule`).toBeGreaterThan(-1);
    const start = dash.indexOf('{', at) + 1;
    return dash.slice(start, dash.indexOf('}', start));
  };
  it('--tab-tick-inset is tickInset for a 48 px tab with its 0.5rem (8 px) top corners, at every tab width', () => {
    const tab = ruleOf('.tab');
    expect(tab).toMatch(/\n\s*height: 48px;/);
    expect(tab).toMatch(/border-radius: 0\.5rem 0\.5rem 0 0;/);
    const m = ruleOf('.tab-container').match(/--tab-tick-inset:\s*(\d+)px;/);
    expect(m, '--tab-tick-inset').not.toBeNull();
    const inset = Number(m![1]);
    expect(inset).toBeGreaterThanOrEqual(2);
    // The narrowest tab: its left room (--tick-room) and right padding (1.5rem) with a one-letter name.
    for (let w = TICK_ROOM_PX + 24 + 8; w <= 1200; w++) expect(tickInset(w, 48, 8), `a ${w} px tab`).toBe(inset);
  });
  it('the tick box is placed at the inset from the tab\'s top and left (on the open tab, past its 2 px edge and 4 px strip)', () => {
    const t = ruleOf('.tab-container > :global(.tick-box)');
    expect(t).toMatch(/top: var\(--tab-tick-inset\);/);
    expect(t).toMatch(/left: var\(--tab-tick-inset\);/);
    expect(t).not.toMatch(/translate/);
    const open = ruleOf('.tab-container:has(> .tab.active) > :global(.tick-box)');
    expect(open).toMatch(/top: calc\(var\(--tab-tick-inset\) \+ 3px\);/);
    // The open tab's top strip (::after) is 4 px from its outer top (top -2px inside a 2 px edge): 3 px past a 1 px edge.
    expect(ruleOf('.tab.active::after')).toMatch(/top: -2px;[\s\S]*height: 4px;/);
    expect(open).toMatch(/left: calc\(var\(--tab-tick-inset\) \+ 1px\);/);
  });
  it('the icon and name start after --tick-room (the same in view and edit mode), clear of the tick, and the right padding is kept', () => {
    expect(ruleOf('.tab')).toMatch(/padding: 0 1\.5rem 0 max\(1\.5rem, var\(--tick-room\)\);/);
    const m = ruleOf('.tab-container').match(/--tab-tick-inset:\s*(\d+)px;/);
    const inset = Number(m![1]);
    // From the tab's outer edge: its edge (1 px, or 2 px open) and --tick-room, against the tick's right.
    expect(1 + TICK_ROOM_PX).toBeGreaterThanOrEqual(inset + TICK_BADGE_PX + 2);
    expect(2 + TICK_ROOM_PX).toBeGreaterThanOrEqual(inset + 1 + TICK_BADGE_PX + 2);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says which files it compares', () =>
    guardCoverage(
      'tickInsetTwin',
      ['src/app.css', 'src/lib/components/Dashboard.svelte', 'src/lib/editor/handleFit.ts', '../tests/prerelease/tickInset.ts'].filter((p) =>
        existsSync(resolve(process.cwd(), p))
      ),
      4
    ));
});
