// Consistency batch G guard (Task 56, audit W1–W3, T1, T3 and the owner's K2 / search additions): cheap grep
// checks so the inconsistencies don't come back.
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');
const read = (rel: string) => readFileSync(join(SRC, rel), 'utf8');
const style = (text: string) => /<style[^>]*>([\s\S]*?)<\/style>/.exec(text)?.[1] ?? '';

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...shippedFiles(p));
    else if (/\.(svelte|ts)$/.test(name) && !/\.test\.ts$/.test(name)) out.push(p);
  }
  return out;
}
const shipped = shippedFiles(SRC).map((p) => ({ p: p.slice(SRC.length + 1), text: readFileSync(p, 'utf8') }));

describe('wording (W1, W2, W3)', () => {
  it('W1: the user\'s own icon category is "Uploads in Settings › Icons" in every message, one source', () => {
    for (const { p, text } of shipped) {
      expect(text, p).not.toMatch(/Icons › Uploads|Uploads category \(Settings|Uploads \(Settings ›/);
    }
    expect(read('lib/icons/iconManage.ts')).toContain("export const UPLOADS_PLACE = picturePlace('Icons', 'Uploads');");
    expect(read('lib/icons/iconManage.ts')).toContain('return `${category} in Settings › ${section}`;');
    // The server's import message names the place the same way (backend api/handlers.go).
    const handlers = readFileSync(resolve(process.cwd(), '../backend/internal/api/handlers.go'), 'utf8');
    expect(handlers).not.toMatch(/Icons \(Uploads\)|icon\(s\) to|Uploads \(Settings ›/);
    expect(handlers).toContain('to Uploads in Settings › Icons');
  });
  it('W2: status checks are On or Off in what the reports say, never "Disabled"', () => {
    for (const rel of ['lib/components/admin/BlockedStatusChecks.svelte', 'lib/components/admin/CheckAllLinks.svelte']) {
      const lines = read(rel).split('\n').filter((l) => !/^\s*(\/\/|\*|\/\*|<!--)/.test(l));
      expect(lines.join('\n'), rel).not.toMatch(/(is|are) Disabled\b|Enable them/);
    }
  });
  it('W3: a minimised folder\'s name counts tiles and folders, never "items"', () => {
    expect(read('lib/components/layout/Folder.svelte')).not.toMatch(/folder with \$\{itemCount\}|'item' : 'items'/);
  });
});

describe('one word for a background image (Task 112)', () => {
  // The owner's ruling (2026-11-21): a background image is a "background" in every piece of text, never a
  // "picture". "Picture" stays only as the generic word for an image file ("That isn't a picture HOPS can
  // use"), where the text can mean an icon or a background.
  const FILES = [
    'lib/components/admin/BackgroundSection.svelte',
    // THE one list and Manage categories (rework 3.4) draw the background screens too, so every word they show
    // for either kind is held to it, and so are the background words they read (PICTURE_WORDS) and From address.
    'lib/components/admin/PictureList.svelte',
    'lib/components/admin/PictureCategoryManager.svelte',
    'lib/pictures/pictureList.ts',
    'lib/components/admin/IconFromAddress.svelte',
    'lib/components/background/backgroundCapabilities.ts',
    'lib/backgrounds/backgroundManage.ts',
    'routes/settings/backgrounds/+page.svelte'
  ];
  it('the background screens\' words never say "picture" (the file-type message aside)', () => {
    for (const rel of FILES) {
      const lines = read(rel)
        .split('\n')
        .filter((l) => !/^\s*(\/\/|\*|\/\*|<!--)/.test(l))
        .filter((l) => !/isn't a picture HOPS can use/.test(l));
      const hits = lines.filter((l) => /(?<=\s)(pictures?(?=[\s,.;?!)'’])|Pictures?(?= [a-z]))/.test(l));
      expect(hits, rel).toEqual([]);
    }
  });
  it('an icon screen says "icon", not "picture", for the unavailable mark and the address box', () => {
    expect(read('lib/components/admin/YourCategories.svelte')).not.toMatch(/Picture unavailable/);
    expect(read('lib/components/admin/IconFromAddress.svelte')).not.toMatch(/Picture's web address/);
  });
});

describe('theme and text size (T1, T3)', () => {
  // The top-of-page banners and Settings' backup problem card: the theme's colours (app.css .status-banner,
  // .btn-secondary), never a fixed colour, so a preset recolours them like every other notice.
  const BANNERS = [
    'lib/components/ParkedDraftBanner.svelte',
    'lib/components/ConflictBanner.svelte',
    'lib/components/VersionMismatchBanner.svelte',
    'lib/components/NoticesBanner.svelte',
    'lib/components/MigrationFailed.svelte',
    'lib/components/admin/BackupsPanel.svelte'
  ];
  it.each(BANNERS)('T1: %s uses no fixed colour', (rel) => {
    expect(style(read(rel)), rel).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|linear-gradient/);
  });
  it('T1: every top-of-page banner uses the one banner look', () => {
    for (const rel of BANNERS.slice(0, 5)) expect(read(rel), rel).toContain('status-banner');
  });
  it('K2: the fix in a folder\'s bar is a normal control: no warning colour in its style', () => {
    const css = style(read('lib/components/layout/Folder.svelte'));
    const rules = [...css.matchAll(/([^{}]*\.bar-box-notes button[^{}]*)\{([^}]*)\}/g)];
    expect(rules.length).toBeGreaterThan(0);
    for (const [, sel, body] of rules) expect(body, sel).not.toMatch(/currentColor|--color-error|--danger|(?:^|[^-])color:\s*inherit/m);
  });
  it('T3: a folder\'s notes follow the text size (rem, never a fixed px text size)', () => {
    expect(style(read('lib/components/layout/Folder.svelte'))).not.toMatch(/font-size:\s*\d+(\.\d+)?px/);
  });
});

describe('the standard close button (owner: search\'s "Esc" box)', () => {
  it('every dialog header draws the one shared × (shared/CloseButton); search has no clickable Esc box', () => {
    for (const rel of ['lib/components/shared/Modal.svelte', 'lib/components/SearchModal.svelte', 'lib/components/PopupModal.svelte', 'lib/components/IframeModal.svelte']) {
      const text = read(rel);
      expect(text, rel).toMatch(/<CloseButton\b/);
      expect(text, rel).not.toMatch(/<button[^>]*close-btn/);
    }
    expect(read('lib/components/SearchModal.svelte')).not.toMatch(/<button[^>]*>\s*<kbd>Esc<\/kbd>/);
  });
});

// Consistency batch K (Task 69, audit R1, R2, E1, T1, P1, P2, X1): cheap checks so it doesn't come back.
describe('restart, errors and notices (batch K)', () => {
  const css = (text: string) => style(text);
  it('R1: one Restart HOPS panel, on Global settings and for a waiting restore on Backups', () => {
    for (const rel of ['routes/settings/global/+page.svelte', 'lib/components/admin/BackupsPanel.svelte']) {
      expect(read(rel), rel).toMatch(/<RestartPanel\b/);
      expect(read(rel), rel).not.toMatch(/Restart HOPS now|<OtherRestartWays\b/);
    }
  });
  it('R2: messages the server writes while it answers say where Restart HOPS is', () => {
    const how = 'restart HOPS (Settings › Global settings › Restart HOPS)';
    // Every product Go file (owner, 2026-12-16: "Every server file"), not only two named ones; it fails over none.
    const bare = /(and|then) restart HOPS\.|restart HOPS to resolve/;
    const goFiles = (dir: string): string[] =>
      readdirSync(dir).flatMap((name) => {
        const p = join(dir, name);
        if (statSync(p).isDirectory()) return goFiles(p);
        return name.endsWith('.go') && !name.endsWith('_test.go') ? [p] : [];
      });
    const server = ['internal', 'cmd'].flatMap((d) => goFiles(resolve(process.cwd(), '../backend', d)));
    expect(server.length, 'server Go files read').toBeGreaterThan(300);
    for (const p of server) expect(readFileSync(p, 'utf8'), p).not.toMatch(bare);
    expect(readFileSync(resolve(process.cwd(), '../backend/internal/api/server_state.go'), 'utf8')).toContain(`const restartHow = "${how}"`);
    expect(read('routes/settings/+layout.svelte')).toMatch(/<OtherRestartWays\b/);
  });
  it('E1: Backups keeps no local copies of the error and warning looks', () => {
    const text = read('lib/components/admin/BackupsPanel.svelte');
    expect(text).not.toMatch(/error-message/);
    for (const [, sel, body] of css(text).matchAll(/([^{}]*\.(?:problem|alert-error|restart-status)[^{}]*)\{([^}]*)\}/g)) {
      expect(body, sel).not.toMatch(/background|border:|color:/);
    }
  });
  it('T1: .info-box, .manage-link and .settings-link are app.css looks only; no filled information icon; no literal colour fallbacks', () => {
    for (const { p, text } of shipped.filter((f) => f.p.endsWith('.svelte'))) {
      expect(css(text), p).not.toMatch(/(^|[\s,}])\.(info-box|manage-link|settings-link)\s*\{/m);
      expect(text, p).not.toMatch(/['"]mdi:information['"]/);
      expect(css(text), p).not.toMatch(/var\(--[a-z0-9-]+,\s*(#|rgba?\(|hsla?\()/);
    }
    const app = readFileSync(join(SRC, 'app.css'), 'utf8');
    for (const cls of ['.info-box {', '.manage-link {', '.settings-link {']) expect(app).toContain(cls);
  });
  it('T1 (review M5): the changed text lines use the warning TEXT token, and white on a solid fill is the theme token', () => {
    for (const rel of ['lib/components/admin/DashboardList.svelte', 'lib/components/admin/OrderList.svelte', 'lib/components/admin/PromoteDialog.svelte', 'lib/components/editor/MoveCopyDialog.svelte', 'lib/components/editor/EditToolbar.svelte']) {
      expect(css(read(rel)), rel).not.toMatch(/(^|[^-])color:\s*var\(--color-warning\)/m);
    }
    expect(css(read('lib/components/editor/EditToolbar.svelte'))).not.toMatch(/color:\s*#fff/);
  });
  it('P1: the one manage link sits under every category drop-down in a dialog and picker', () => {
    for (const rel of ['lib/components/admin/DiscoveryCategoryField.svelte', 'lib/components/admin/BackgroundSection.svelte', 'lib/components/admin/IconPickerModal.svelte', 'lib/components/admin/EditPictureDialog.svelte', 'lib/components/editor/DashboardEditModal.svelte']) {
      expect(read(rel), rel).toMatch(/<ManageLink\b/);
    }
    expect(read('lib/components/admin/DetectorEditModal.svelte')).toMatch(/<DiscoveryCategoryField[^>]*\bmanageLink\b/);
    expect(read('lib/components/admin/BackgroundSection.svelte')).not.toMatch(/createBackgroundCategory|Add category/);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('wordingThemeGuard', shippedFiles(SRC), 300));
});
