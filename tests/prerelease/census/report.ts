// Turns a census run (census-out/data/*.json) into:
//   census-out/report.md    the findings: looks per role, rulebook differences, clipped text,
//                           contrast failures, unnamed icon-only buttons, failed captures
//   census-out/index.html   the gallery: every screenshot, grouped by kind, side by side
//   census-out/census.json  everything, for digging further
// It never fails quietly: a state that wasn't captured is listed first, in both files.

import * as fs from 'node:fs';
import * as path from 'node:path';
import type { CensusElement } from './collect';
import { ALL_SIZES, DATA_DIR, OUT_DIR, RUN_FILE, SEED_FILE, SIZES_PER_STATE, THEMES, type Seed, type StateRecord } from './paths';
import { RULEBOOK, RULEBOOK_SOURCE } from './rulebook-map';
import { STATES, sizesOf, type Kind } from './states';

type Place = { state: string; sel: string; text: string };
type LookGroup = { key: string; look: Record<string, string>; places: Place[] };

// Only the sizes some state uses: dark·desktop, light·desktop, dark·edit-720, light·edit-720, …, dark·phone, light·phone.
const USED_SIZES = ALL_SIZES.filter((z) => STATES.some((s) => sizesOf(s).some((x) => x.id === z.id)));
const VARIANTS = THEMES.flatMap((t) => USED_SIZES.map((s) => ({ id: `${t.id}·${s.id}`, theme: t.id, size: s.id })))
  .sort((a, b) => USED_SIZES.findIndex((s) => s.id === a.size) - USED_SIZES.findIndex((s) => s.id === b.size));
const PRIMARY = VARIANTS[0].id;
const KIND_ORDER: Kind[] = ['dashboard', 'settings page', 'other page', 'dialog', 'question', 'menu', 'pop-up', 'toast', 'empty or no match', 'load error', 'banner', 'signed out'];
const PROP_ORDER = ['color', 'background', 'font-size', 'font-weight', 'font-style', 'line-height', 'text-decoration', 'padding', 'radius', 'border', 'height', 'font'];

const lookKey = (l: Record<string, string>) => PROP_ORDER.filter((p) => p in l).map((p) => `${p}=${l[p]}`).join('|');
const lookText = (l: Record<string, string>) => PROP_ORDER.filter((p) => p in l).map((p) => `${p} ${l[p]}`).join(' · ');
const md = (s: string) => s.replace(/\|/g, '\\|').replace(/</g, '&lt;').replace(/\n/g, ' ');
const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

function placesText(places: Place[], max = 5): string {
  const states = new Set(places.map((p) => p.state));
  const shown = places.slice(0, max).map((p) => `\`${p.state}\` \`${md(p.sel)}\`${p.text ? ` "${md(p.text)}"` : ''}`);
  const more = places.length > max ? ` … and ${places.length - max} more` : '';
  return `${places.length} element${places.length === 1 ? '' : 's'} in ${states.size} state${states.size === 1 ? '' : 's'}: ${shown.join('; ')}${more}`;
}

function borderColours(border: string): string[] {
  return border === 'none' ? [] : Array.from(border.matchAll(/#[0-9a-f]{6}(?:\/[\d.]+)?|transparent/g)).map((m) => m[0]);
}

/** Does a measured look satisfy an expected property? Returns the measured value when it doesn't. */
function differs(prop: string, look: Record<string, string>, want: string): string | null {
  if (prop === 'border-color') {
    const cs = borderColours(look.border ?? 'none');
    if (!cs.length) return 'no border';
    return cs.every((c) => c === want) ? null : (look.border ?? '');
  }
  const have = look[prop];
  if (have === undefined) return null;
  if (prop === 'background') return have.replace(/ \+ image$/, '') === want ? null : have;
  if (prop === 'text-decoration') return have.split(' ').includes(want) || have === want ? null : have;
  return have === want ? null : have;
}

export function buildReport(): { reportPath: string; galleryPath: string; summary: string } {
  const run = fs.existsSync(RUN_FILE) ? JSON.parse(fs.readFileSync(RUN_FILE, 'utf8')) : {};
  const records: StateRecord[] = fs.existsSync(DATA_DIR)
    ? fs.readdirSync(DATA_DIR).filter((f) => f.endsWith('.json')).map((f) => JSON.parse(fs.readFileSync(path.join(DATA_DIR, f), 'utf8')))
    : [];
  const byKey = new Map(records.map((r) => [`${r.state.id}__${r.theme}`, r]));
  const notRun: string[] = [];
  for (const s of STATES) for (const t of THEMES) if (!byKey.has(`${s.id}__${t.id}`)) notRun.push(`${s.id} · ${t.id}`);
  const failed: { state: string; variant: string; error: string; shot: string }[] = [];
  let seed: Seed | null = null;
  try {
    seed = JSON.parse(fs.readFileSync(SEED_FILE, 'utf8'));
  } catch {
    seed = null;
  }
  const seedProblems = seed
    ? Object.entries(seed.items).filter(([, v]) => !v.ok).map(([k, v]) => `${k}: ${v.error}`)
    : [`no seed record (${SEED_FILE}): census-setup.ts didn't finish, so the seeded states can't be reached`];
  const stubbedHosts = new Map<string, Set<string>>();
  let okCaptures = 0;

  // role -> variant -> lookKey -> group
  const looks = new Map<string, Map<string, Map<string, LookGroup>>>();
  const expectedBy = new Map<string, Record<string, Record<string, string>>>();
  const undefinedTokens = new Set<string>();
  const clipped = new Map<string, { state: string; sel: string; role: string; text: string; how: string; hasTitle: boolean; variants: string[] }>();
  const contrast = new Map<string, { state: string; sel: string; role: string; text: string; worst: number; need: number; fg: string; bg: string; size: string; variants: string[] }>();
  const unnamed = new Map<string, { sel: string; missing: string[]; accessibleName: string; states: Set<string>; variants: Set<string>; count: number }>();
  const unmeasured = new Map<string, number>();
  let exempt = 0;
  let textCount = 0;
  let iconButtons = 0;
  let elementCount = 0;
  const blocked = new Map<string, Set<string>>();
  const pageErrors = new Map<string, Set<string>>();
  const perState = new Map<string, { clipped: number; contrast: number; unnamed: number }>();

  for (const r of records) {
    for (const u of r.blocked) (blocked.get(u) ?? blocked.set(u, new Set()).get(u)!).add(r.state.id);
    for (const u of r.stubbed ?? []) (stubbedHosts.get(u) ?? stubbedHosts.set(u, new Set()).get(u)!).add(r.state.id);
    for (const e of r.pageErrors) (pageErrors.get(e) ?? pageErrors.set(e, new Set()).get(e)!).add(r.state.id);
    const ps = perState.get(r.state.id) ?? { clipped: 0, contrast: 0, unnamed: 0 };
    perState.set(r.state.id, ps);
    for (const c of r.captures) {
      const variant = `${r.theme}·${c.size}`;
      if (!c.ok || !c.result) {
        failed.push({ state: r.state.id, variant, error: c.error ?? 'no result', shot: c.shot });
        continue;
      }
      okCaptures++;
      const res = c.result;
      if (!expectedBy.has(variant)) expectedBy.set(variant, res.expected);
      res.undefinedTokens.forEach((t) => undefinedTokens.add(t));
      exempt += res.contrastExempt;
      textCount += res.textCount;
      iconButtons += res.iconButtonCount;
      elementCount += res.elements.length;
      for (const el of res.elements as CensusElement[]) {
        const byVariant = looks.get(el.role) ?? looks.set(el.role, new Map()).get(el.role)!;
        const groups = byVariant.get(variant) ?? byVariant.set(variant, new Map()).get(variant)!;
        const k = lookKey(el.look);
        const g = groups.get(k) ?? groups.set(k, { key: k, look: el.look, places: [] }).get(k)!;
        g.places.push({ state: r.state.id, sel: el.sel, text: el.text });
      }
      for (const f of res.clipped) {
        const kind = f.how.split(':')[0];
        // Apart by hover name: the same text excused on desktop (a hover card) is not excused on a phone.
        const k = `${r.state.id}|${f.sel}|${kind}|${f.hasTitle}`;
        const e = clipped.get(k) ?? clipped.set(k, { state: r.state.id, sel: f.sel, role: f.role, text: f.text, how: f.how, hasTitle: f.hasTitle, variants: [] }).get(k)!;
        e.variants.push(variant);
        ps.clipped++;
      }
      for (const f of res.contrast) {
        const k = `${r.state.id}|${f.sel}|${f.role}`;
        const e = contrast.get(k) ?? contrast.set(k, { state: r.state.id, sel: f.sel, role: f.role, text: f.text, worst: f.ratio, need: f.need, fg: f.fg, bg: f.bg, size: f.size, variants: [] }).get(k)!;
        e.variants.push(`${variant} ${f.ratio}:1`);
        if (f.ratio < e.worst) Object.assign(e, { worst: f.ratio, fg: f.fg, bg: f.bg });
        ps.contrast++;
      }
      for (const f of res.iconButtons) {
        // One finding per control, not per row: the same button in a list repeats with each row's name.
        const base = f.sel.replace(/ \[aria-label="[^"]*"\]$/, '').replace(/#[^ >]+/g, '');
        const k = `${base}|${f.missing.join(',')}`;
        const e = unnamed.get(k) ?? unnamed.set(k, { sel: base, missing: f.missing, accessibleName: f.accessibleName, states: new Set(), variants: new Set(), count: 0 }).get(k)!;
        e.count++;
        e.states.add(r.state.id);
        e.variants.add(variant);
        ps.unnamed++;
      }
      for (const u of res.contrastUnmeasured) unmeasured.set(u.why, (unmeasured.get(u.why) ?? 0) + 1);
    }
  }

  // ---- headline numbers
  const multiLook = [...looks.entries()].filter(([, v]) => [...v.values()].some((g) => g.size > 1)).map(([role]) => role).sort();
  const noAccName = [...unnamed.values()].filter((u) => u.missing.includes('accessible name'));
  const noHoverName = [...unnamed.values()].filter((u) => !u.missing.includes('accessible name'));
  const hardClips = [...clipped.values()].filter((c) => !(c.how.startsWith('ellipsis') && c.hasTitle));
  const totalCaptures = STATES.length * THEMES.length * SIZES_PER_STATE;
  const lines: string[] = [];
  const summary = [
    `Census: ${okCaptures} of ${totalCaptures} captures OK (${STATES.length} states × ${THEMES.length} themes × ${SIZES_PER_STATE} sizes each)` +
      (failed.length || notRun.length ? `; ${failed.length} FAILED, ${notRun.length} state·theme NOT RUN` : '') +
      (seedProblems.length ? `; ${seedProblems.length} fixture(s) NOT SEEDED` : ''),
    `  roles with more than one look: ${multiLook.length} of ${looks.size}`,
    `  clipped text: ${clipped.size} (${hardClips.length} with no way to see the rest)`,
    `  contrast below the minimum: ${contrast.size}`,
    // What it skipped is said, never silent: text over a picture, a gradient or a drawn shape can't be measured.
    `  text whose contrast couldn't be measured (over a picture, gradient or drawn folder shape): ${[...unmeasured.values()].reduce((a, n) => a + n, 0)}`,
    `  icon-only buttons with no accessible name: ${noAccName.length}; with a name but no hover name: ${noHoverName.length}`
  ].join('\n');

  lines.push('# HOPS screen census');
  lines.push('');
  lines.push(`Run: started ${run.startedAt ?? '?'}, report built ${new Date().toISOString()}. Harness HOPS only (fresh data folder, the seeded Sample). ` +
    `Sizes: ${USED_SIZES.map((s) => `${s.id} ${s.width}×${s.height}`).join(', ')} (each state at two: desktop and phone; or desktop and edit-720 where it needs editing or Settings, edit-1024 where it exists only on a tab's grid in edit mode; or narrow-600 and phone where it says the window is too narrow to edit). Themes: ${THEMES.map((t) => `${t.id} (${t.preset} preset, ${t.mode})`).join(', ')}. ` +
    'Phone width is the 375px window in desktop Chrome (a fine pointer), so touch-only rules (44px targets) are not measured.');
  lines.push('');
  lines.push(`Rulebook compared: ${RULEBOOK_SOURCE} (census/rulebook-map.ts).`);
  lines.push('');
  lines.push('```');
  lines.push(summary);
  lines.push('```');
  lines.push('');

  // ---- failures first
  lines.push('## Captures that failed');
  lines.push('');
  for (const sp of seedProblems) lines.push(`- **FIXTURE NOT SEEDED** ${md(sp)}`);
  if (!failed.length && !notRun.length && !seedProblems.length) lines.push('None: every fixture was seeded, and every state was reached and measured in every theme and size.');
  for (const n of notRun) lines.push(`- **NOT RUN** \`${n}\`: the test wrote no result (it crashed, timed out or was skipped).`);
  for (const f of failed) lines.push(`- **FAILED** \`${f.state}\` ${f.variant}: ${md(f.error)} (screenshot of what was shown: shots/${f.shot})`);
  lines.push('');

  // ---- looks per role
  lines.push('## Looks per role');
  lines.push('');
  lines.push('Distinct looks per role in each theme and size. A look is the computed colour, background, font size and weight, ' +
    'style, line height, decoration, padding, radius, border, family (and height for buttons, fields, chips, badges, tabs and menu items). ' +
    `Details below are for ${PRIMARY}; the phone sections list only looks that the desktop size of the same theme doesn't have. ` +
    'Disabled and chosen (pressed, selected, current) controls are counted under their own role, e.g. "button-primary (disabled)". ' +
    'Tones by meaning (a red and a green toast, a warning and an info badge) count as different looks: read them against rulebook entry 2.');
  lines.push('');
  lines.push(`| Role | ${VARIANTS.map((v) => v.id).join(' | ')} | Elements (${PRIMARY}) |`);
  lines.push(`|---|${VARIANTS.map(() => '---:').join('|')}|---:|`);
  const roles = [...looks.keys()].sort();
  for (const role of roles) {
    const v = looks.get(role)!;
    const n = (id: string) => v.get(id)?.size ?? 0;
    const els = [...(v.get(PRIMARY)?.values() ?? [])].reduce((a, g) => a + g.places.length, 0);
    lines.push(`| ${role}${multiLook.includes(role) ? ' **(>1)**' : ''} | ${VARIANTS.map((x) => n(x.id)).join(' | ')} | ${els} |`);
  }
  lines.push('');
  for (const role of roles) {
    const v = looks.get(role)!;
    const groups = [...(v.get(PRIMARY)?.values() ?? [])].sort((a, b) => b.places.length - a.places.length);
    lines.push(`### ${role} — ${groups.length} look${groups.length === 1 ? '' : 's'} (${PRIMARY})`);
    lines.push('');
    if (!groups.length) lines.push(`(not seen at ${PRIMARY})`);
    const base = groups[0];
    groups.forEach((g, i) => {
      if (i === 0) lines.push(`1. **Most used:** ${md(lookText(g.look))}  \n   ${placesText(g.places)}`);
      else {
        const diff = PROP_ORDER.filter((p) => g.look[p] !== base.look[p]).map((p) => `${p} **${md(g.look[p] ?? '–')}** (most used: ${md(base.look[p] ?? '–')})`);
        lines.push(`${i + 1}. Differs in ${diff.join(', ')}  \n   ${placesText(g.places)}`);
      }
    });
    for (const t of THEMES) {
      const desk = v.get(`${t.id}·desktop`);
      const phone = v.get(`${t.id}·phone`);
      if (!phone) continue;
      const extra = [...phone.values()].filter((g) => !desk?.has(g.key));
      if (!extra.length) continue;
      lines.push('');
      lines.push(`Phone-only looks (${t.id}·phone):`);
      for (const g of extra.sort((a, b) => b.places.length - a.places.length).slice(0, 8)) lines.push(`- ${md(lookText(g.look))}  \n  ${placesText(g.places, 3)}`);
      if (extra.length > 8) lines.push(`- … and ${extra.length - 8} more (census.json)`);
    }
    lines.push('');
  }

  // ---- rulebook comparison
  lines.push('## Against the rulebook');
  lines.push('');
  lines.push(`Source: ${RULEBOOK_SOURCE}. Expected values are resolved in each theme, so a token is compared with what it means there.`);
  if (undefinedTokens.size) lines.push(`\n**Tokens the rulebook names that HOPS doesn't define yet:** ${[...undefinedTokens].map((t) => `\`${t}\``).join(', ')} (the comparison for those properties reports every element).`);
  lines.push('');
  let ruleDiffs = 0;
  for (const [role, rule] of Object.entries(RULEBOOK)) {
    const v = looks.get(role);
    lines.push(`### ${role} — rulebook ${rule.entry}`);
    if (!v) {
      lines.push('\nNot seen in any state.\n');
      continue;
    }
    const out: string[] = [];
    for (const variant of VARIANTS) {
      const want = expectedBy.get(variant.id)?.[role];
      const groups = v.get(variant.id);
      if (!want || !groups) continue;
      let total = 0;
      const bad = new Map<string, Place[]>();
      for (const g of groups.values()) {
        total += g.places.length;
        for (const [prop, w] of Object.entries(want)) {
          const have = differs(prop, g.look, w);
          if (have === null) continue;
          const k = `${prop}: **${md(have)}**, rulebook ${md(w)}`;
          (bad.get(k) ?? bad.set(k, []).get(k)!).push(...g.places);
        }
      }
      const off = new Set([...bad.values()].flat());
      out.push(`- ${variant.id}: ${total - off.size} of ${total} elements match` + (bad.size ? '' : '.'));
      for (const [k, ps] of [...bad.entries()].sort((a, b) => b[1].length - a[1].length)) {
        out.push(`  - ${k} — ${placesText(ps, 3)}`);
        ruleDiffs++;
      }
    }
    lines.push('');
    lines.push(`Expected: ${Object.entries(rule.expect).map(([p, w]) => `${p} \`${w}\``).join(', ')}${rule.phone ? `; at phone width ${Object.entries(rule.phone).map(([p, w]) => `${p} \`${w}\``).join(', ')}` : ''}.`);
    lines.push('');
    lines.push(...out);
    lines.push('');
  }

  // ---- clipped
  lines.push('## Clipped text');
  lines.push('');
  lines.push('Text wider (or taller) than its box in buttons, fields, drop-downs, chips, badges, tabs, menu items, labels and links, ' +
    'plus any text cut short with "…". "Has a hover name" means the full text shows on hover and keyboard focus: a `title`, or the HOPS pop-up of the tile, folder or button it is in (`data-hover-popup`; rulebook 33).');
  lines.push('');
  if (!clipped.size) lines.push('None.');
  const clipSorted = [...clipped.values()].sort((a, b) => Number(a.how.startsWith('ellipsis') && a.hasTitle) - Number(b.how.startsWith('ellipsis') && b.hasTitle) || a.state.localeCompare(b.state));
  for (const c of clipSorted) {
    lines.push(`- \`${c.state}\` ${c.role} \`${md(c.sel)}\` "${md(c.text)}" — ${md(c.how)}${c.hasTitle ? ' (has a hover name)' : ''} — in ${c.variants.join(', ')}`);
  }
  lines.push('');

  // ---- contrast
  lines.push('## Contrast below the minimum');
  lines.push('');
  lines.push('WCAG: 4.5:1, or 3:1 for large text (24px, or 18.66px bold). Disabled controls are exempt ' +
    `(${exempt} text elements skipped as disabled). ${textCount} text elements were checked.`);
  if (unmeasured.size) lines.push(`Not measurable (text over a picture or gradient): ${[...unmeasured.entries()].map(([w, n]) => `${n} × ${w}`).join('; ')}.`);
  lines.push('');
  if (!contrast.size) lines.push('None.');
  for (const c of [...contrast.values()].sort((a, b) => a.worst - b.worst)) {
    lines.push(`- **${c.worst}:1** (needs ${c.need}) \`${c.state}\` ${c.role} \`${md(c.sel)}\` "${md(c.text)}" — ${c.fg} on ${c.bg}, ${c.size} — ${c.variants.join(', ')}`);
  }
  lines.push('');

  // ---- icon-only buttons
  lines.push('## Icon-only buttons without a name');
  lines.push('');
  lines.push(`Rulebook 16: every icon-only button has an accessible name and a hover name (\`title\`, or its own HOPS pop-up marked \`data-hover-popup\`). ${iconButtons} icon-only buttons were seen in all.`);
  lines.push('');
  lines.push(`### No accessible name (${noAccName.length})`);
  lines.push('');
  if (!noAccName.length) lines.push('None.');
  for (const u of noAccName) lines.push(`- \`${md(u.sel)}\` — missing ${u.missing.join(' and ')} — in ${[...u.states].join(', ')}`);
  lines.push('');
  lines.push(`### A name but no hover name (${noHoverName.length})`);
  lines.push('');
  if (!noHoverName.length) lines.push('None.');
  for (const u of noHoverName) lines.push(`- \`${md(u.sel)}\` (e.g. "${md(u.accessibleName)}"; ${u.count} seen) — in ${[...u.states].slice(0, 6).join(', ')}${u.states.size > 6 ? ` and ${u.states.size - 6} more` : ''}`);
  lines.push('');

  // ---- run health
  lines.push('## Run health');
  lines.push('');
  lines.push(`- Requests to other hosts refused in the browser: ${blocked.size ? '' : 'none.'}`);
  for (const [u, s] of blocked) lines.push(`  - ${md(u)} (from ${[...s].join(', ')})`);
  lines.push(`- Outside addresses answered by the census in the browser (never contacted): ${stubbedHosts.size ? '' : 'none.'}`);
  for (const [u, s] of stubbedHosts) lines.push(`  - ${md(u)} (from ${[...s].join(', ')})`);
  lines.push(`- Page errors (uncaught exceptions in the page): ${pageErrors.size ? '' : 'none.'}`);
  for (const [e, s] of pageErrors) lines.push(`  - ${md(e)} (in ${[...s].join(', ')})`);
  lines.push(`- Elements measured: ${elementCount}.`);
  lines.push('');

  const reportPath = path.join(OUT_DIR, 'report.md');
  fs.mkdirSync(OUT_DIR, { recursive: true });
  fs.writeFileSync(reportPath, lines.join('\n'));

  // ---- census.json: everything
  const looksJson: Record<string, Record<string, LookGroup[]>> = {};
  for (const [role, v] of looks) {
    looksJson[role] = {};
    for (const [variant, groups] of v) looksJson[role][variant] = [...groups.values()].sort((a, b) => b.places.length - a.places.length);
  }
  fs.writeFileSync(
    path.join(OUT_DIR, 'census.json'),
    JSON.stringify({ run, failed, notRun, looks: looksJson, clipped: [...clipped.values()], contrast: [...contrast.values()],
      iconButtons: [...unnamed.values()].map((u) => ({ ...u, states: [...u.states], variants: [...u.variants] })), ruleDiffs }, null, 1)
  );

  // ---- gallery
  const galleryPath = path.join(OUT_DIR, 'index.html');
  fs.writeFileSync(galleryPath, gallery(records, failed, notRun, summary, perState));

  fs.writeFileSync(RUN_FILE, JSON.stringify({ ...run, status: failed.length || notRun.length ? 'finished with failures' : 'finished', finishedAt: new Date().toISOString(),
    captures: { ok: okCaptures, failed: failed.length, notRun: notRun.length * SIZES_PER_STATE, total: totalCaptures } }, null, 2));
  return { reportPath, galleryPath, summary };
}

function gallery(
  records: StateRecord[],
  failed: { state: string; variant: string; error: string; shot: string }[],
  notRun: string[],
  summary: string,
  perState: Map<string, { clipped: number; contrast: number; unnamed: number }>
): string {
  const rec = new Map(records.map((r) => [`${r.state.id}__${r.theme}`, r]));
  const sections = KIND_ORDER.map((kind) => {
    const states = STATES.filter((s) => s.kind === kind);
    if (!states.length) return '';
    const cards = states.map((s) => {
      const counts = perState.get(s.id);
      const badges = counts ? `<span class="counts">clipped ${counts.clipped} · contrast ${counts.contrast} · unnamed icon buttons ${counts.unnamed}</span>` : '';
      const cells = sizesOf(s).flatMap((size) => THEMES.map((t) => {
        const r = rec.get(`${s.id}__${t.id}`);
        const cap = r?.captures.find((c) => c.size === size.id);
        const label = `${t.id} · ${size.id}`;
        if (!cap) return `<figure class="cell missing"><div class="ph">NOT RUN</div><figcaption>${label}</figcaption></figure>`;
        const bad = cap.ok ? '' : `<div class="err">FAILED: ${esc(cap.error ?? '')}</div>`;
        const img = cap.shotError ? `<div class="ph">no screenshot: ${esc(cap.shotError)}</div>` : `<a href="shots/${esc(cap.shot)}" target="_blank"><img loading="lazy" src="shots/${esc(cap.shot)}" alt="${esc(`${s.title}, ${label}`)}"></a>`;
        return `<figure class="cell ${size.id}${cap.ok ? '' : ' failed'}">${bad}${img}<figcaption>${label}${cap.note ? ` — ${esc(cap.note)}` : ''}</figcaption></figure>`;
      })).join('');
      return `<article id="${esc(s.id)}"><h3>${esc(s.title)} <code>${esc(s.id)}</code></h3><p class="meta">${esc(s.path)} ${badges}</p><div class="cells">${cells}</div></article>`;
    }).join('');
    return `<section id="k-${kind.replace(/\W+/g, '-')}"><h2>${esc(kind)} (${states.length})</h2>${cards}</section>`;
  }).join('');
  const fails = failed.length || notRun.length
    ? `<div class="alarm"><strong>Some captures failed</strong><ul>${notRun.map((n) => `<li>NOT RUN ${esc(n)}</li>`).join('')}${failed.map((f) => `<li><a href="#${esc(f.state)}">${esc(f.state)}</a> ${esc(f.variant)}: ${esc(f.error)}</li>`).join('')}</ul></div>`
    : '';
  const toc = KIND_ORDER.filter((k) => STATES.some((s) => s.kind === k)).map((k) => `<a href="#k-${k.replace(/\W+/g, '-')}">${esc(k)}</a>`).join(' · ');
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>HOPS screen census</title>
<style>
:root { --bg: #f6f7f9; --fg: #1b1f24; --muted: #59636e; --card: #fff; --line: #d6dbe1; --bad: #b42318; --badbg: #fde8e7; }
@media (prefers-color-scheme: dark) { :root { --bg: #111418; --fg: #e8ebee; --muted: #a3acb6; --card: #1b2026; --line: #333b44; --bad: #ff8a80; --badbg: #3a1714; } }
* { box-sizing: border-box; }
body { margin: 0; padding: 16px; background: var(--bg); color: var(--fg); font: 15px/1.5 system-ui, sans-serif; }
h1 { margin: 0 0 8px; } h2 { margin: 32px 0 8px; border-bottom: 1px solid var(--line); text-transform: capitalize; }
h3 { margin: 0 0 4px; font-size: 16px; } code { font-size: 12px; color: var(--muted); }
pre { background: var(--card); border: 1px solid var(--line); padding: 8px 12px; overflow-x: auto; }
article { background: var(--card); border: 1px solid var(--line); border-radius: 8px; padding: 12px; margin: 12px 0; }
.meta { margin: 0 0 8px; color: var(--muted); font-size: 13px; } .counts { margin-left: 8px; }
.cells { display: grid; grid-template-columns: repeat(2, minmax(0, 3fr)) repeat(2, minmax(0, 1fr)); gap: 8px; align-items: start; }
@media (max-width: 800px) { .cells { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
figure { margin: 0; } figure img { width: 100%; border: 1px solid var(--line); display: block; max-height: 520px; object-fit: cover; object-position: top; }
figcaption { font-size: 12px; color: var(--muted); }
.failed img { outline: 3px solid var(--bad); } .err, .alarm { color: var(--bad); background: var(--badbg); padding: 4px 8px; font-size: 13px; }
.alarm { border: 1px solid var(--bad); border-radius: 6px; margin: 12px 0; }
.ph { padding: 24px 8px; text-align: center; border: 1px dashed var(--line); color: var(--muted); }
nav a { color: inherit; }
</style></head><body>
<h1>HOPS screen census</h1>
<p>Every state at two sizes (desktop and phone, or 720 px where it needs editing or Settings) in a dark and a light theme, grouped by kind. Findings: <a href="report.md">report.md</a> · raw data: <a href="census.json">census.json</a></p>
<pre>${esc(summary)}</pre>
${fails}
<nav>${toc}</nav>
${sections}
</body></html>`;
}
