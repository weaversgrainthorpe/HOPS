// THE list of screen states the census visits (Task 79). Keep it in this one file, and add a state
// whenever HOPS gains a page, dialog, pop-up, menu or message, so the census grows with HOPS.
//
// Each state starts at `path` on the harness's own HOPS (the seeded Sample dashboard and the
// built-in icons, backgrounds and detectors), runs `setup` to reach the state, and is measured
// inside `scope` (by default: the front dialog for dialogs and questions, the menu for menus, the
// toast for toasts, the whole page otherwise). `ready` must be visible for a capture to count; a
// state that can't be reached is a FAILED capture in the report, never a silent gap.
//
// Rules for setups: never press the button that does a question's dangerous action (Delete,
// Factory reset, Restart HOPS, Restore); never start anything that contacts another host (Check
// all links, a scan of anything but 127.0.0.1); Cancel or leave dialogs as they are.

import * as fs from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, type Page, type Route } from '@playwright/test';
import { recordEditLeases, startScan } from '../helpers';
import { DESKTOP, EDIT_NARROWEST, EDIT_SIZES, GRID_SMALL, NARROW_SIZES, PHONE, SEED_FILE, SIZES, STACKED_EDIT_SIZES, type Seed, type Size } from './paths';

export type Kind =
  | 'dashboard'
  | 'settings page'
  | 'other page'
  | 'dialog'
  | 'question'
  | 'menu'
  | 'pop-up'
  | 'toast'
  | 'empty or no match'
  | 'load error'
  | 'banner'
  | 'signed out';

export interface CensusState {
  id: string;
  kind: Kind;
  title: string;
  path: string;
  /** Visit without the signed-in session. */
  signedOut?: boolean;
  setup?: (page: Page) => Promise<void>;
  /** What to measure (CSS selector; the last visible match). Default by kind. */
  scope?: string;
  /** Must be visible for the capture to count. Default: the scope, else `main, body`. */
  ready?: string;
  /** The two sizes it is captured at (paths.ts). Default SIZES (desktop, then phone). EDIT_SIZES (desktop,
   *  then 720 px) for a state that needs editing or Settings: a window narrower than 720 px can't edit or
   *  open Settings by design (Task 109), so the state doesn't exist at phone width; the messages saying so
   *  are states of their own (NARROW_SIZES). */
  sizes?: readonly [Size, Size];
  /** At the second size set the state up again from the start instead of resizing the open state. */
  redoAtPhone?: boolean;
  /** When resizing to the second size closes the state (menus close on resize), this reopens it in the
   *  same page. Without it, the state is set up again from `path`. */
  atPhone?: (page: Page) => Promise<void>;
  /** Screenshot the whole page height (long pages). Default true for pages, false otherwise. */
  fullPage?: boolean;
  /** Outside hosts (matched on the host name) that the browser answers itself with a small census
   *  page instead of refusing: an "inside HOPS" tile's frame. They are never contacted. */
  fakeHosts?: RegExp;
}

/** The two sizes a state is captured at. */
export const sizesOf = (s: CensusState): readonly [Size, Size] => s.sizes ?? SIZES;

export const DEFAULT_SCOPE: Partial<Record<Kind, string>> = {
  dialog: '[role=dialog], [role=alertdialog]',
  question: '[role=dialog], [role=alertdialog]',
  menu: '[role=menu]',
  toast: '.toast'
};

// ---------------------------------------------------------------- helpers for setups

/** The file the Import dialog's reading is shown for (the converters' own test fixture). */
const IMPORT_PREVIEW_FILE = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../../backend/internal/converters/testdata/dashy-leftout.yml');

/** frontend/src/lib/stores/phoneScreen.ts EDIT_TOO_NARROW_TEXT: the words a window too narrow to edit says. */
const TOO_NARROW_TEXT = 'To edit or open Settings, make this window at least 720 px wide.';

const settled = (page: Page, ms = 350) => page.waitForTimeout(ms);

async function onSample(page: Page, tab?: string) {
  await expect(page.locator('.tab-canvas .entry').first()).toBeVisible({ timeout: 10_000 });
  if (tab) {
    await page.getByRole('tab', { name: `Switch to ${tab} tab`, exact: true }).click();
    await settled(page);
  }
}

async function editMode(page: Page) {
  await onSample(page);
  await page.getByRole('button', { name: 'Enter edit mode' }).click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

/** A folder is the first item holding its name; a tile inside a folder the last (the innermost: its folder holds its text too). */
async function contextMenuOn(page: Page, name: string, innermost = false) {
  const nodes = page.locator('.tab-canvas [data-node-id]', { hasText: name });
  const target = innermost ? nodes.last() : nodes.first();
  await target.click({ button: 'right', position: { x: 12, y: 12 } });
  await expect(page.getByRole('menu')).toBeVisible();
}

async function editNode(page: Page, name: string, innermost = false) {
  await editMode(page);
  await contextMenuOn(page, name, innermost);
  await page.getByRole('menuitem', { name: 'Edit' }).first().click();
  await expect(page.getByRole('dialog')).toBeVisible();
}

async function dialogTab(page: Page, name: string) {
  const dlg = page.getByRole('dialog').last();
  await dlg.getByRole('tab', { name }).click();
  await settled(page);
}

async function settingsReady(page: Page) {
  await expect(page.getByRole('heading', { level: 2 }).first()).toBeVisible({ timeout: 10_000 });
  await settled(page, 500);
}

/** THE Manage categories dialog of a Settings page (Task 96): every category's Edit and Delete are in it. */
async function manageCategories(page: Page) {
  await page.getByRole('button', { name: 'Manage categories', exact: true }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByRole('dialog').getByRole('list', { name: 'Your categories' })).toBeVisible();
}

async function search(page: Page, text: string) {
  const box = page.getByRole('searchbox', { name: 'Search' }).or(page.getByRole('textbox', { name: 'Search', exact: true })).first();
  await box.fill(text);
  await settled(page, 500);
}

async function fail(page: Page, pattern: RegExp, status = 500) {
  await page.route(pattern, (route: Route) =>
    route.request().method() === 'GET'
      ? route.fulfill({ status, contentType: 'application/json', body: JSON.stringify({ error: 'census: this read was made to fail on purpose' }) })
      : route.fallback()
  );
}

async function sampleId(page: Page): Promise<string> {
  const cfg = await (await page.request.get('/api/config')).json();
  const d = cfg.dashboards.find((x: { path: string }) => x.path === '/sample-3-2');
  if (!d) throw new Error('the seeded Sample dashboard is missing');
  return d.id;
}


/** A fixture census-setup.ts seeded; a failed seed fails the state with its reason. */
function seeded(name: string): Record<string, unknown> {
  let seed: Seed;
  try {
    seed = JSON.parse(fs.readFileSync(SEED_FILE, 'utf8'));
  } catch (e) {
    throw new Error(`the census fixtures weren't seeded (${SEED_FILE}): ${e instanceof Error ? e.message : e}`);
  }
  const item = seed.items[name];
  if (!item) throw new Error(`census fixture "${name}" was never seeded`);
  if (!item.ok) throw new Error(`census fixture "${name}" couldn't be seeded: ${item.error}`);
  return item;
}

async function onCensus(page: Page) {
  seeded('dashboard');
  if (!/\/census$/.test(new URL(page.url()).pathname)) await page.goto('/census');
  await expect(page.locator('.tab-canvas .entry').first()).toBeVisible({ timeout: 10_000 });
  await settled(page);
}

/** The Census folders dashboard in edit mode, its folder served narrower than its minimum, as
 *  folder-below-min.spec does (no write path makes one; the stored folder is changed in the browser only). */
async function smallFolderEditing(p: Page) {
  seeded('small-folder');
  await p.route('**/api/config', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const resp = await route.fetch();
    const cfg = await resp.json();
    for (const d of cfg.dashboards ?? []) for (const t of d.tabs ?? []) for (const n of t.items ?? []) {
      if (n.id === 'census-small-folder') n.placement = { ...n.placement, w: 3, h: 8 };
    }
    return route.fulfill({ response: resp, json: cfg });
  });
  await p.reload();
  await expect(p.locator('.tab-canvas [data-node-id="census-small-folder"]').first()).toBeVisible({ timeout: 10_000 });
  await p.getByRole('button', { name: 'Enter edit mode' }).click();
  await expect(p.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

async function censusEdit(page: Page) {
  await onCensus(page);
  await page.getByRole('button', { name: 'Enter edit mode' }).click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await contextMenuOn(page, 'Alpha');
  await page.getByRole('menuitem', { name: 'Duplicate' }).click();
  await settled(page);
}

const json = (route: Route, status: number, body: unknown, headers: Record<string, string> = {}) =>
  route.fulfill({ status, contentType: 'application/json', headers, body: JSON.stringify(body) });

/** The remote script run, answered in the browser: HOPS's /api/runs calls for the census run never reach
 *  the helper (a synthetic run with output, an error line and a failed end). */
async function stubScriptRun(page: Page) {
  const helper = seeded('helper');
  await page.route(/\/api\/runs(\/|\?|$)/, (route) => {
    const u = new URL(route.request().url());
    const m = route.request().method();
    if (m === 'GET' && u.pathname === '/api/runs/tile') return json(route, 200, { computer: helper.id, computerName: helper.name || 'census computer' });
    if (m === 'POST' && u.pathname === '/api/runs') return json(route, 200, { runId: 'census-run', existing: false });
    if (m === 'GET' && u.pathname === '/api/runs') return json(route, 200, []);
    if (m === 'GET' && u.pathname === '/api/runs/census-run/events') {
      const ev = (id: number, event: string, data: unknown) => `id: ${id}\nevent: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
      return route.fulfill({
        status: 200,
        contentType: 'text/event-stream',
        body:
          ev(1, 'out', { line: 'Checking the census computer…' }) +
          ev(2, 'out', { line: 'Disk /data: 71% used' }) +
          ev(3, 'err', { line: 'warning: backup folder is missing' }) +
          ev(4, 'end', { status: 'failed', exitCode: 1, durationMs: 4200 })
      });
    }
    return route.fallback();
  });
}

const deadLink = (extra: Record<string, unknown>) => ({
  id: 'census-alpha', name: 'Alpha', url: 'https://census-alpha.example.lan/', dashboardId: 'census-dash', dashboardPath: '/census',
  dashboardName: 'Census', tabId: 'census-tab', folderIds: [], path: ['Census', 'Main'], ...extra
});

// ---------------------------------------------------------------- the states

export const STATES: CensusState[] = [
  // ---- dashboards
  { id: 'dash-home', kind: 'dashboard', title: 'Sample, Home tab', path: '/sample-3-2', setup: (p) => onSample(p) },
  { id: 'dash-homelab', kind: 'dashboard', title: 'Sample, Homelab tab', path: '/sample-3-2', setup: (p) => onSample(p, 'Homelab') },
  { id: 'dash-tiles', kind: 'dashboard', title: 'Sample, Tiles tab', path: '/sample-3-2', setup: (p) => onSample(p, 'Tiles') },
  { id: 'dash-folders', kind: 'dashboard', title: 'Sample, Folders tab', path: '/sample-3-2', setup: (p) => onSample(p, 'Folders') },
  { id: 'dash-look', kind: 'dashboard', title: 'Sample, Look tab', path: '/sample-3-2', setup: (p) => onSample(p, 'Look') },
  {
    id: 'dash-folder-open', kind: 'dashboard', title: 'Sample, a folder opened in place', path: '/sample-3-2',
    setup: async (p) => { await onSample(p, 'Folders'); await p.getByRole('button', { name: /^Lab, folder/ }).click(); await settled(p, 600); }
  },
  { id: 'dash-edit', sizes: EDIT_SIZES, kind: 'dashboard', title: 'Sample in edit mode', path: '/sample-3-2', setup: editMode },
  {
    id: 'dash-not-found', kind: 'other page', title: 'A dashboard address that does not exist', path: '/no-such-dashboard',
    setup: (p) => settled(p, 1200)
  },

  // ---- dashboard dialogs
  { id: 'dlg-tile-edit', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit tile', path: '/sample-3-2', setup: (p) => editNode(p, 'Reddit', true) },
  { id: 'dlg-folder-edit', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit folder', path: '/sample-3-2', setup: (p) => editNode(p, 'Search') },
  {
    // Task 147: the same Tab order dialog, on the draft (right-click a tab › Tab order…).
    id: 'dlg-tab-order', sizes: EDIT_SIZES, kind: 'dialog', title: 'Tab order (edit mode)', path: '/sample-3-2',
    setup: async (p) => {
      await editMode(p);
      await p.getByRole('tab', { name: 'Switch to Home tab' }).click({ button: 'right' });
      await p.getByRole('menuitem', { name: 'Tab order…' }).click();
      await expect(p.getByRole('dialog', { name: /^Tab order: / })).toBeVisible();
    }
  },
  {
    id: 'dlg-tab-edit', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit tab', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Edit Home tab' }).click({ force: true }); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-add-tile', sizes: EDIT_SIZES, kind: 'dialog', title: 'New tile', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Add tile' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-add-folder', sizes: EDIT_SIZES, kind: 'dialog', title: 'New folder', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Add folder' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-add-tab', sizes: EDIT_SIZES, kind: 'dialog', title: 'New tab', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Add tab' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  ...(['Name', 'Header', 'Background', 'Settings'] as const).map((t): CensusState => ({
    id: `dlg-dashboard-edit-${t.toLowerCase()}`, sizes: EDIT_SIZES, kind: 'dialog', title: `Edit dashboard, ${t}`, path: '/sample-3-2',
    setup: async (p) => {
      await editMode(p);
      await p.getByRole('button', { name: 'Edit dashboard' }).click();
      await expect(p.getByRole('dialog')).toBeVisible();
      if (t !== 'Name') await dialogTab(p, t);
    }
  })),
  {
    id: 'dlg-move-copy', sizes: EDIT_SIZES, kind: 'dialog', title: 'Move or copy to…', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Reddit', true); await p.getByRole('menuitem', { name: 'Move or copy to…' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-icon-edit', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit icon (from the tile dialog)', path: '/sample-3-2',
    setup: async (p) => { await editNode(p, 'Reddit', true); await p.getByRole('dialog').getByRole('button', { name: /Edit icon/ }).first().click(); await expect(p.getByRole('dialog')).toHaveCount(2); }
  },
  {
    id: 'dlg-icon-picker', sizes: EDIT_SIZES, kind: 'dialog', title: 'Icon picker (from Edit icon)', path: '/sample-3-2',
    setup: async (p) => {
      await editNode(p, 'Reddit', true);
      await p.getByRole('dialog').getByRole('button', { name: /Edit icon/ }).first().click();
      await expect(p.getByRole('dialog')).toHaveCount(2);
      await p.getByRole('dialog').last().getByRole('button', { name: /Choose|Browse|library/i }).first().click();
      await expect(p.getByRole('dialog')).toHaveCount(3);
      await settled(p, 800);
    }
  },
  {
    id: 'q-discard', sizes: EDIT_SIZES, kind: 'question', title: 'Discard unsaved changes?', path: '/sample-3-2',
    setup: async (p) => {
      await editMode(p);
      await contextMenuOn(p, 'Reddit', true);
      await p.getByRole('menuitem', { name: 'Duplicate' }).click();
      await settled(p);
      await p.getByRole('button', { name: 'Discard' }).click();
      await expect(p.locator('[role=dialog], [role=alertdialog]')).toBeVisible();
    }
  },
  {
    id: 'q-delete-tile', sizes: EDIT_SIZES, kind: 'question', title: 'Delete a tile? (from the tile dialog)', path: '/sample-3-2',
    setup: async (p) => {
      await editNode(p, 'Reddit', true);
      await p.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
      await settled(p);
    }
  },

  // ---- navbar dialogs, menus and pop-ups
  { id: 'dlg-theme', kind: 'dialog', title: 'Theme settings', path: '/sample-3-2', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Theme settings' }).click(); } },
  { id: 'dlg-help', kind: 'dialog', title: 'Help', path: '/sample-3-2', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Help' }).click(); } },
  { id: 'dlg-about', kind: 'dialog', title: 'About HOPS', path: '/sample-3-2', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: /^About HOPS/ }).click(); } },
  { id: 'dlg-search', kind: 'dialog', title: 'Search', path: '/sample-3-2', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Search', exact: true }).click(); await p.keyboard.type('a'); await settled(p, 500); } },
  {
    id: 'nomatch-search', kind: 'empty or no match', title: 'Search, nothing matches', path: '/sample-3-2', scope: '[role=dialog]',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Search', exact: true }).click(); await p.keyboard.type('zzqqxx'); await settled(p, 500); }
  },
  {
    id: 'dlg-export', sizes: EDIT_SIZES, kind: 'dialog', title: 'Export dashboards', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Export dashboards' }).click(); }
  },
  {
    id: 'menu-switcher', kind: 'menu', title: 'Dashboard switcher', path: '/sample-3-2',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: /switch dashboard/ }).click(); }
  },
  { id: 'menu-tile', sizes: EDIT_SIZES, kind: 'menu', title: 'Tile menu (edit mode)', path: '/sample-3-2', setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Reddit', true); }, atPhone: (p) => contextMenuOn(p, 'Reddit', true) },
  { id: 'menu-folder', sizes: EDIT_SIZES, kind: 'menu', title: 'Folder menu (edit mode)', path: '/sample-3-2', setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Search'); }, atPhone: (p) => contextMenuOn(p, 'Search') },
  {
    id: 'menu-tile-size', sizes: EDIT_SIZES, kind: 'menu', title: 'Tile menu, Size sub-menu', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Reddit', true); await p.getByRole('menuitem', { name: /^Size/ }).click(); await settled(p); },
    atPhone: async (p) => { await contextMenuOn(p, 'Reddit', true); await p.getByRole('menuitem', { name: /^Size/ }).click(); await settled(p); }
  },
  {
    id: 'menu-tab', sizes: EDIT_SIZES, kind: 'menu', title: 'Tab menu (edit mode)', path: '/sample-3-2',
    setup: async (p) => { await editMode(p); await p.getByRole('tab', { name: 'Switch to Home tab' }).click({ button: 'right' }); await expect(p.getByRole('menu')).toBeVisible(); },
    atPhone: async (p) => { await p.getByRole('tab', { name: 'Switch to Home tab' }).click({ button: 'right' }); await expect(p.getByRole('menu')).toBeVisible(); }
  },
  {
    id: 'pop-hover-card', kind: 'pop-up', title: 'Hover card on a tile', path: '/sample-3-2', scope: '.hover-card',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Open Google' }).hover(); await expect(p.locator('.hover-card')).toBeVisible(); await settled(p, 400); }
  },
  {
    // A card with a note line under the description (Google's and Router's cards have only a name and a
    // description): Google served with no address, in the browser only, says it won't open.
    id: 'pop-hover-card-notes', kind: 'pop-up', title: 'Hover card on a tile, with a note (a tile with no address)', path: '/sample-3-2', scope: '.hover-card',
    setup: async (p) => {
      await p.route('**/api/config', async (route) => {
        if (route.request().method() !== 'GET') return route.fallback();
        const resp = await route.fetch();
        const cfg = await resp.json();
        const visit = (items: { id?: string; link?: { url: string }; folder?: { items: unknown[] } }[]) => {
          for (const n of items) {
            if (n.id === 's32-google' && n.link) n.link.url = '';
            visit((n.folder?.items ?? []) as typeof items);
          }
        };
        for (const d of cfg.dashboards ?? []) for (const t of d.tabs ?? []) visit(t.items ?? []);
        return route.fulfill({ response: resp, json: cfg });
      });
      await p.reload();
      await onSample(p);
      await p.getByRole('button', { name: 'Open Google' }).hover();
      await expect(p.locator('.hover-card')).toContainText('No address: this tile will not open');
      await settled(p, 400);
    }
  },
  {
    id: 'pop-backend', kind: 'pop-up', title: 'Connection status tip', path: '/sample-3-2', scope: '[role=tooltip]',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Connected to HOPS' }).click(); }
  },

  // ---- Settings pages
  { id: 'set-dashboards', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Dashboards', path: '/settings/dashboards', setup: settingsReady },
  {
    id: 'set-dashboards-new', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Dashboards, New dashboard form', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'New dashboard' }).click(); await settled(p); }
  },
  { id: 'set-add-to-hops', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Dashboards › Add to HOPS bookmark', path: '/settings/dashboards/add-to-hops', setup: settingsReady },
  { id: 'set-dead-links', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Dashboards › Dead links', path: '/settings/dashboards/dead-links', setup: settingsReady },
  { id: 'set-duplicates', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Dashboards › Duplicates', path: '/settings/dashboards/duplicates', setup: settingsReady },
  { id: 'set-blocked', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Dashboards › Blocked status checks', path: '/settings/dashboards/blocked-status-checks', setup: settingsReady },
  {
    // Task 147: Tab order is a dialog over the list (a row's Tab order button), no longer a page.
    id: 'set-tab-order', sizes: EDIT_SIZES, kind: 'dialog', title: 'Settings › Dashboards, Tab order dialog', path: '/settings/dashboards',
    setup: async (p) => {
      await sampleId(p);
      await settingsReady(p);
      await p.locator('[data-dashboard-row]', { has: p.getByText('/sample-3-2', { exact: true }) }).locator('[data-tab-order-button]').click();
      await expect(p.getByRole('dialog', { name: /^Tab order: / })).toBeVisible();
    }
  },
  { id: 'set-icons', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Icons', path: '/settings/icons', setup: settingsReady },
  { id: 'set-backgrounds', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Backgrounds', path: '/settings/backgrounds', setup: settingsReady },
  { id: 'set-global', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Global settings', path: '/settings/global', setup: settingsReady },
  {
    id: 'set-global-advanced', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Global settings, advanced settings shown', path: '/settings/global',
    setup: async (p) => { await settingsReady(p); for (const b of await p.getByRole('button', { name: /^Show the \d+ advanced/ }).all()) await b.click(); await settled(p); }
  },
  { id: 'set-discovery', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Discovery (no scan yet)', path: '/settings/discovery', setup: settingsReady },
  { id: 'set-discovery-new', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Discovery › New discovery scan', path: '/settings/discovery/new', setup: settingsReady },
  {
    // Settings › Discovery shows the latest scan itself (phase 3.7c).
    id: 'set-discovery-results', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Discovery (a stopped loopback scan)', path: '/settings/discovery',
    setup: async (p) => { await startScan(p); await p.goto('/settings/discovery'); await settingsReady(p); await settled(p, 600); }
  },
  { id: 'set-detectors', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Discovery › Detectors', path: '/settings/discovery/detectors', setup: settingsReady },
  { id: 'set-diagnostics', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Discovery › Diagnostics', path: '/settings/discovery/diagnostics', setup: settingsReady },
  { id: 'set-helpers', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › HOPS helpers', path: '/settings/helpers', setup: settingsReady },
  { id: 'set-backups', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Backups', path: '/settings/backups', setup: settingsReady },
  { id: 'set-database', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Database', path: '/settings/database', setup: settingsReady },
  { id: 'set-logs', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Logs', path: '/settings/logs', setup: settingsReady },
  { id: 'set-password', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Password', path: '/settings/password', setup: settingsReady },
  { id: 'set-reset', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Factory reset', path: '/settings/reset', setup: settingsReady },
  { id: 'page-add', sizes: EDIT_SIZES, kind: 'other page', title: 'Add to HOPS', path: '/add?url=https%3A%2F%2Fcensus.example.lan%2F&title=Census%20page', setup: (p) => settled(p, 1200) },

  // ---- Settings dialogs and questions
  {
    id: 'dlg-import', sizes: EDIT_SIZES, kind: 'dialog', title: 'Import dashboards', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Import', exact: true }).click(); }
  },
  {
    // Task 144's reading of a chosen file (a dry run: nothing is written). Dashy's left-out fixture has
    // lines in both lists, what it will bring in and what it will leave out.
    id: 'dlg-import-preview', sizes: EDIT_SIZES, kind: 'dialog', title: 'Import dashboards: a file chosen, its reading shown', path: '/settings/dashboards',
    setup: async (p) => {
      await settingsReady(p);
      await p.getByRole('button', { name: 'Import', exact: true }).click();
      await p.getByTestId('import-file').setInputFiles(IMPORT_PREVIEW_FILE);
      await expect(p.getByTestId('import-kind')).toHaveText('A Dashy file', { timeout: 10_000 });
      await expect(p.getByTestId('import-leave-out')).toBeVisible();
    }
  },
  {
    id: 'dlg-qr', sizes: EDIT_SIZES, kind: 'dialog', title: 'QR code', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Show QR code for Sample 3.2' }).click(); await settled(p, 600); }
  },
  {
    id: 'dlg-dashboard-edit-settings-page', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit dashboard (from Settings › Dashboards)', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Edit dashboard Sample 3.2' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'q-delete-dashboard', sizes: EDIT_SIZES, kind: 'question', title: 'Delete "Sample 3.2"?', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Delete Sample 3.2' }).click(); }
  },
  {
    id: 'set-icons-from-address', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Icons, From address panel', path: '/settings/icons',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'From address' }).click(); }
  },
  {
    id: 'pop-preview-thumb', sizes: EDIT_SIZES, kind: 'pop-up', title: 'Icon preview pop-up (Settings › Icons)', path: '/settings/icons', scope: '[role=tooltip]',
    setup: async (p) => { await settingsReady(p); await p.locator('button.preview-thumb').first().hover(); await expect(p.locator('[role=tooltip]').first()).toBeVisible(); await settled(p, 400); }
  },
  {
    id: 'dlg-background-edit', sizes: EDIT_SIZES, kind: 'dialog', title: 'Background of a place (from Settings › Backgrounds)', path: '/settings/backgrounds',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Edit Sample › Home/ }).first().click(); await expect(p.getByRole('dialog')).toBeVisible(); await settled(p, 600); }
  },
  {
    id: 'q-restart', sizes: EDIT_SIZES, kind: 'question', title: 'Restart HOPS?', path: '/settings/global',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Restart HOPS' }).first().click(); }
  },
  {
    id: 'dlg-detector-new', sizes: EDIT_SIZES, kind: 'dialog', title: 'Add detector', path: '/settings/discovery/detectors',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Add detector' }).click(); }
  },
  {
    id: 'dlg-detector-edit', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit a built-in detector', path: '/settings/discovery/detectors',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Edit AdGuard Home' }).click(); }
  },
  // Edit category (Task 80, owner ruling AI3): a detector category's has Name and Icon.
  {
    id: 'dlg-category-edit-detector', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit category (detector: Name and Icon)', path: '/settings/discovery/detectors',
    setup: async (p) => { seeded('discovery-category'); await settingsReady(p); await manageCategories(p); await p.getByRole('button', { name: 'Edit category Census lab' }).click(); await expect(p.getByRole('dialog')).toHaveCount(2); }
  },
  {
    id: 'set-helpers-add', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › HOPS helpers, Add a computer', path: '/settings/helpers',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Add a computer' }).click(); await settled(p, 600); }
  },
  {
    id: 'q-restore-backup', sizes: EDIT_SIZES, kind: 'question', title: 'Restore a backup?', path: '/settings/backups',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Restore / }).first().click(); }
  },
  {
    id: 'q-delete-backup', sizes: EDIT_SIZES, kind: 'question', title: 'Delete a backup?', path: '/settings/backups',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Delete the backup from / }).first().click(); }
  },
  {
    id: 'q-factory-reset', sizes: EDIT_SIZES, kind: 'question', title: 'Factory reset?', path: '/settings/reset',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Factory reset' }).click(); }
  },

  // ---- toasts
  {
    id: 'toast-success', sizes: EDIT_SIZES, kind: 'toast', title: 'Toast: done (Copied)', path: '/settings/icons',
    setup: async (p) => {
      await p.context().grantPermissions(['clipboard-read', 'clipboard-write']);
      await settingsReady(p);
      await p.getByRole('button', { name: /^Copy name / }).first().click();
      await expect(p.locator('.toast')).toBeVisible();
    }
  },
  {
    id: 'toast-error', sizes: EDIT_SIZES, kind: 'toast', title: "Toast: couldn't (the dashboard is being edited elsewhere)", path: '/sample-3-2',
    setup: async (p) => {
      // Another browser holds the edit lease: a second context enters edit mode first.
      const other = await p.context().browser()!.newContext({ storageState: await p.context().storageState() });
      const q = await other.newPage();
      try {
        await q.goto(new URL('/sample-3-2', p.url()).toString());
        await editMode(q);
        await onSample(p);
        await p.getByRole('button', { name: 'Enter edit mode' }).click();
        await expect(p.locator('.toast')).toBeVisible();
      } finally {
        await q.getByRole('button', { name: 'Exit edit mode' }).click().catch(() => {});
        await other.close();
      }
    }
  },

  // ---- empty and no-match
  { id: 'nomatch-icons', sizes: EDIT_SIZES, kind: 'empty or no match', title: 'Settings › Icons, nothing matches', path: '/settings/icons', setup: async (p) => { await settingsReady(p); await search(p, 'zzqqxx'); } },
  { id: 'nomatch-backgrounds', sizes: EDIT_SIZES, kind: 'empty or no match', title: 'Settings › Backgrounds, nothing matches', path: '/settings/backgrounds', setup: async (p) => { await settingsReady(p); await search(p, 'zzqqxx'); } },
  { id: 'nomatch-detectors', sizes: EDIT_SIZES, kind: 'empty or no match', title: 'Detectors, Yours (none yet)', path: '/settings/discovery/detectors', setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Yours/ }).first().click(); await settled(p); } },

  // ---- load errors (the read is made to fail in the browser; the server is untouched)
  { id: 'err-icons', sizes: EDIT_SIZES, kind: 'load error', title: "Settings › Icons, couldn't load", path: '/settings/icons', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/icons(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-backgrounds', sizes: EDIT_SIZES, kind: 'load error', title: "Settings › Backgrounds, couldn't load", path: '/settings/backgrounds', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/backgrounds(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-global', sizes: EDIT_SIZES, kind: 'load error', title: "Settings › Global settings, couldn't load", path: '/settings/global', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/settings(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-discovery', sizes: EDIT_SIZES, kind: 'load error', title: "Settings › Discovery, couldn't load", path: '/settings/discovery', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/discovery\/scan(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-detectors', sizes: EDIT_SIZES, kind: 'load error', title: "Detectors, couldn't load", path: '/settings/discovery/detectors', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/discovery\/detectors(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-helpers', sizes: EDIT_SIZES, kind: 'load error', title: "Settings › HOPS helpers, couldn't load", path: '/settings/helpers', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/helpers(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-backups', sizes: EDIT_SIZES, kind: 'load error', title: "Settings › Backups, couldn't load", path: '/settings/backups', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/backups(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-logs', sizes: EDIT_SIZES, kind: 'load error', title: "Settings › Logs, couldn't load", path: '/settings/logs', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/logs(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-dashboard', kind: 'load error', title: "Dashboard, couldn't load (the configuration read fails)", path: '/sample-3-2', ready: 'button:has-text("Retry")', setup: async (p) => { await fail(p, /\/api\/config(\?|$)/); await p.reload(); await settled(p, 1500); } },


  // ---- seeded by census-setup.ts (the Census dashboard, an icon in use, a category with icons)
  { id: 'dash-census', kind: 'dashboard', title: 'Census dashboard (seeded: uploaded icon, remote script tile)', path: '/census', setup: onCensus },
  {
    id: 'q-delete-icon-in-use', sizes: EDIT_SIZES, kind: 'question', title: 'Delete an icon in use ("Delete anyway")', path: '/settings/icons',
    // Your icons are the one list's Source Yours (rework 3.4): under Both the seeded icon is paged among the built-ins.
    setup: async (p) => { seeded('icon-in-use'); await settingsReady(p); await p.getByLabel('Source', { exact: true }).selectOption('yours'); await settled(p, 500); await p.getByRole('button', { name: 'Delete census-icon', exact: true }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'q-delete-category', sizes: EDIT_SIZES, kind: 'question', title: 'Delete a category with icons', path: '/settings/icons',
    setup: async (p) => { seeded('icon-category'); await settingsReady(p); await manageCategories(p); await p.getByRole('button', { name: 'Delete category Census icons' }).click(); await expect(p.locator('[role=dialog], [role=alertdialog]')).toHaveCount(2); }
  },
  {
    id: 'dlg-category-edit', sizes: EDIT_SIZES, kind: 'dialog', title: 'Edit category (icon: Name only)', path: '/settings/icons',
    setup: async (p) => { seeded('icon-category'); await settingsReady(p); await manageCategories(p); await p.getByRole('button', { name: 'Edit category Census icons' }).click(); await expect(p.getByRole('dialog')).toHaveCount(2); }
  },
  {
    id: 'dlg-iframe', kind: 'dialog', title: 'A tile opened inside HOPS (the site is a census stub)', path: '/census', fakeHosts: /^census-frame\.example\.lan$/,
    setup: async (p) => { await onCensus(p); await p.getByRole('button', { name: 'Open Inside HOPS' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); await settled(p, 600); }
  },
  {
    id: 'dlg-ask-each-time', kind: 'dialog', title: 'A tile that asks each time how to open', path: '/census',
    setup: async (p) => { await onCensus(p); await p.getByRole('button', { name: 'Open Ask each time' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-script-run', kind: 'dialog', title: 'Remote script run pop-up (the run is stubbed in the browser)', path: '/census',
    setup: async (p) => {
      await stubScriptRun(p);
      await onCensus(p);
      await p.locator('.tab-canvas [data-node-id="census-script"] button').first().click();
      await expect(p.getByRole('dialog')).toBeVisible();
      await expect(p.getByRole('dialog')).toContainText('warning: backup folder is missing');
      await settled(p, 500);
    }
  },
  {
    id: 'dash-recently-used', kind: 'dashboard', title: 'Census dashboard with Recently used', path: '/census', ready: '[data-recent-row]',
    setup: async (p) => {
      await onCensus(p);
      await p.evaluate((dash) => {
        const now = Date.now();
        localStorage.setItem('hops_recent_on', 'on');
        localStorage.setItem('hops_recent_tiles', JSON.stringify({ v: 1, d: { [dash]: [
          { id: 'census-charlie', count: 5, last: now }, { id: 'census-bravo', count: 3, last: now - 60_000 }, { id: 'census-alpha', count: 1, last: now - 120_000 }
        ] } }));
      }, seeded('dashboard').id as string);
      await p.reload();
      await expect(p.locator('[data-recent-row]')).toBeVisible({ timeout: 10_000 });
    }
  },
  {
    id: 'menu-recently-used', kind: 'menu', title: 'Recently used options menu', path: '/census',
    setup: async (p) => {
      await onCensus(p);
      await p.evaluate((dash) => {
        localStorage.setItem('hops_recent_on', 'on');
        localStorage.setItem('hops_recent_tiles', JSON.stringify({ v: 1, d: { [dash]: [{ id: 'census-alpha', count: 2, last: Date.now() }] } }));
      }, seeded('dashboard').id as string);
      await p.reload();
      await p.getByRole('button', { name: 'Recently used options' }).click();
      await expect(p.getByRole('menu')).toBeVisible();
    },
    atPhone: async (p) => { await p.getByRole('button', { name: 'Recently used options' }).click(); await expect(p.getByRole('menu')).toBeVisible(); }
  },
  {
    id: 'pop-reveal-note', sizes: [DESKTOP, GRID_SMALL], kind: 'pop-up', title: "A folder's warning pop-up (stored below its minimum, served so in the browser; edit mode)", path: '/census-folders', scope: '.reveal-note-pop',
    setup: async (p) => {
      await smallFolderEditing(p);
      await p.locator('[data-folder-notes-mark]').first().click();
      await expect(p.locator('.reveal-note-pop')).toBeVisible();
    },
    atPhone: async (p) => { await p.locator('[data-folder-notes-mark]').first().click(); await expect(p.locator('.reveal-note-pop')).toBeVisible(); }
  },
  {
    // The same folder in a stacked tab (a canvas under 768 px) in edit mode: drawn full width, its note is in
    // a strip under its tiles (no warning mark there). At the narrowest editing width and an iPad mini upright.
    id: 'dash-folder-notes-strip', sizes: STACKED_EDIT_SIZES, kind: 'dashboard', title: "A folder's notes strip in a stacked tab (stored below its minimum, served so in the browser; edit mode)", path: '/census-folders',
    ready: '[data-folder-notes="census-small-folder"]',
    setup: async (p) => {
      await smallFolderEditing(p);
      await expect(p.locator('[data-folder-notes="census-small-folder"]')).toContainText("This folder isn't big enough");
    }
  },
  {
    id: 'menu-helper-manage', sizes: EDIT_SIZES, kind: 'menu', title: 'HOPS helpers, a computer\'s Manage menu (it has no menu role: measured by its id)', path: '/settings/helpers', scope: '[role=menu], [id^="manage-menu-"]',
    setup: async (p) => { seeded('helper'); await settingsReady(p); await p.getByRole('button', { name: 'Manage' }).first().click(); await settled(p); }
  },

  // ---- banners and notices (made in the browser: route interception, offline mode)
  {
    id: 'banner-parked-draft', sizes: EDIT_SIZES, kind: 'banner', title: 'Unsaved changes kept after signing out (parked draft)', path: '/census', ready: '.parked-banner',
    setup: async (p) => {
      const leases = recordEditLeases(p);
      await censusEdit(p);
      // The save finds the session gone (401, made in the browser): the draft is parked.
      await p.route(/\/api\/dashboards\/[^/]+$/, (r) => (r.request().method() === 'GET' ? r.fallback() : json(r, 401, { error: 'not signed in' })));
      await p.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
      await expect(p.locator('.parked-banner')).toBeVisible();
      // If the server still holds this page's lease (only the browser thinks it was signed out), give it
      // back so the next state can edit the Census dashboard. Already given back is fine too.
      const dash = seeded('dashboard').id as string;
      const token = leases.get(dash);
      if (token) {
        const c = (await p.context().cookies()).find((x) => x.name === 'hops_csrf')?.value ?? '';
        const r = await p.request.delete(`/api/dashboards/${dash}/edit-lease`, { headers: { 'X-CSRF-Token': c, 'Content-Type': 'application/json' }, data: JSON.stringify({ token }) });
        if (!r.ok()) throw new Error(`couldn't give back the Census edit lease: HTTP ${r.status()} ${await r.text()}`);
      }
    }
  },
  {
    id: 'banner-conflict', sizes: EDIT_SIZES, kind: 'banner', title: 'Save refused: the dashboard changed elsewhere (conflict)', path: '/census', ready: '.conflict-banner',
    setup: async (p) => {
      await censusEdit(p);
      await p.route(/\/api\/dashboards\/[^/]+$/, (r) => (r.request().method() === 'GET' ? r.fallback() : json(r, 409, { error: 'conflict', currentRevision: 99 })));
      await p.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
      await expect(p.locator('.conflict-banner')).toBeVisible();
    }
  },
  {
    id: 'banner-offline', kind: 'banner', title: "Can't reach the HOPS server (HOPS stops answering)", path: '/sample-3-2', ready: "text=Can't reach the HOPS server",
    // HOPS's own probe decides, not the browser's guess (network.ts): its requests get no answer, and the browser's
    // offline event asks for a probe now. Retry then makes the dot in the bar look again as well.
    setup: async (p) => {
      await onSample(p);
      // Its pictures stay: a browser keeps them, and a routed request passes that copy by.
      await p.route('**/api/**', (r) => (r.request().resourceType() === 'image' ? r.fallback() : r.abort()));
      await p.evaluate(() => window.dispatchEvent(new Event('offline')));
      const banner = p.getByRole('status').filter({ hasText: "Can't reach the HOPS server" });
      await expect(banner).toBeVisible();
      await banner.getByRole('button', { name: 'Retry' }).click();
      await expect(p.getByRole('button', { name: "Can't reach HOPS" })).toBeVisible();
    }
  },
  {
    id: 'banner-version', kind: 'banner', title: 'This page is an older copy of HOPS (version mismatch)', path: '/sample-3-2', ready: '.version-banner',
    setup: async (p) => {
      await p.route(/\/api\/version(\?|$)/, async (r) => {
        const real = await r.fetch();
        const body = await real.json();
        return json(r, 200, { ...body, version: '9.9.9' }, Object.fromEntries(Object.entries(real.headers()).filter(([k]) => /^x-/i.test(k))));
      });
      await p.reload();
      await expect(p.locator('.version-banner')).toBeVisible({ timeout: 20_000 });
    }
  },
  {
    id: 'set-dead-links-results', sizes: EDIT_SIZES, kind: 'settings page', title: 'Settings › Dashboards › Dead links, with results (answered in the browser)', path: '/settings/dashboards/dead-links',
    setup: async (p) => {
      seeded('dashboard');
      const at = new Date().toISOString();
      await p.route('**/api/dead-links', (r) => json(r, 200, {
        checksEnabled: true, thresholdHours: 168, historyStartedAt: '2026-09-01T00:00:00Z', checkedTiles: 6,
        links: [deadLink({ failingSince: new Date(Date.now() - 9 * 86_400_000).toISOString(), lastChecked: at, lastError: 'HTTP 502' })]
      }));
      await p.route('**/api/dead-links/check-all**', (r) => json(r, 200, { last: {
        id: 'census-scan', state: 'done', total: 6, sshTotal: 1, checked: 5, answered: 3, startedAt: at, finishedAt: at,
        notChecked: { sshScripts: 1, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 }, insideHops: { checked: 0, refused: [], unknown: [], unanswered: 0 },
        failed: [
          deadLink({ order: 0, reason: "Offline: the name couldn't be found; edit the tile and check the name in its address", kind: 'connect', ssh: false, watched: false }),
          deadLink({ id: 'census-bravo', name: 'Bravo', url: 'https://census-bravo.example.lan/', order: 1, reason: "Offline: the service says it's unavailable (503)", kind: 'http5', ssh: false, watched: true })
        ]
      } }));
      await p.reload();
      await settingsReady(p);
      await expect(p.locator('[data-dead-link]').first()).toBeVisible();
    }
  },
  {
    id: 'dlg-forced-password', kind: 'dialog', title: 'Set a new password (forced, as on first sign-in)', path: '/sample-3-2',
    setup: async (p) => {
      await p.route(/\/api\/auth\/check(\?|$)/, async (r) => {
        const real = await r.fetch();
        return json(r, 200, { ...(await real.json()), mustChangePassword: true });
      });
      await p.reload();
      await expect(p.getByRole('heading', { name: 'Set a new password' })).toBeVisible({ timeout: 10_000 });
    }
  },

  // ---- too narrow to edit (Task 109): below 720 px a window can't edit or open Settings, and says so. Each
  // state is set up again at each size (600 px, then a 375 px phone), where the words differ.
  {
    id: 'narrow-dashboard', sizes: NARROW_SIZES, redoAtPhone: true, kind: 'dashboard', title: "Sample signed in, too narrow to edit: no pencil or gear (at 600 px the note in the pencil's place, pressed)", path: '/sample-3-2',
    ready: '.tab-canvas .entry',
    setup: async (p) => {
      await onSample(p);
      await expect(p.getByRole('button', { name: 'Enter edit mode' })).toHaveCount(0);
      await expect(p.getByRole('link', { name: /^Settings( \(you're signed in\))?$/ })).toHaveCount(0);
      if ((p.viewportSize()?.width ?? 0) <= PHONE.width) {
        // A phone shows dashboards only: no pencil, no note, no gear; ☰ holds the rest (Task 92).
        await expect(p.getByTestId('edit-too-narrow')).toHaveCount(0);
        await expect(p.getByRole('button', { name: 'Menu', exact: true })).toBeVisible();
        return;
      }
      // The note is dimmed (aria-disabled, so it keeps focus and presses): Enter says its words, as a click does.
      const note = p.getByTestId('edit-too-narrow');
      await expect(note).toHaveAttribute('aria-label', TOO_NARROW_TEXT);
      await note.focus();
      await p.keyboard.press('Enter');
      await expect(p.locator('.toast', { hasText: TOO_NARROW_TEXT })).toBeVisible();
    }
  },
  {
    id: 'narrow-settings', sizes: NARROW_SIZES, redoAtPhone: true, kind: 'other page', title: 'Settings, too narrow: the bigger-window message', path: '/settings/global',
    ready: '[data-testid="needs-bigger-screen"]',
    setup: async (p) => {
      const phone = (p.viewportSize()?.width ?? 0) <= PHONE.width;
      await expect(p.getByTestId('needs-bigger-screen')).toContainText(phone ? 'Settings needs a bigger screen.' : TOO_NARROW_TEXT);
      await expect(p.locator('.settings-shell')).toHaveCount(0);
    }
  },
  {
    id: 'narrow-add', sizes: NARROW_SIZES, redoAtPhone: true, kind: 'other page', title: 'Add to HOPS, too narrow: the bigger-window message', path: '/add?url=https%3A%2F%2Fcensus.example.lan%2F&title=Census%20page',
    ready: '[data-testid="needs-bigger-screen"]',
    setup: async (p) => {
      const phone = (p.viewportSize()?.width ?? 0) <= PHONE.width;
      await expect(p.getByTestId('needs-bigger-screen')).toContainText(
        phone ? 'Adding a page to HOPS needs a bigger screen.' : 'To add a page to HOPS, make this window at least 720 px wide.'
      );
    }
  },
  {
    id: 'q-narrow-unsaved', sizes: NARROW_SIZES, redoAtPhone: true, kind: 'question', title: 'Unsaved changes? (the window turned too narrow to edit)', path: '/sample-3-2',
    setup: async (p) => {
      // Edited at a width that edits, then made narrow: edit mode ends the way Stop editing ends it.
      const size = p.viewportSize()!;
      await p.setViewportSize({ width: EDIT_NARROWEST.width, height: size.height });
      await editMode(p);
      await contextMenuOn(p, 'Reddit', true);
      await p.getByRole('menuitem', { name: 'Duplicate' }).click();
      await expect(p.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ })).toBeEnabled();
      await p.setViewportSize(size);
      const q = p.locator('[role=dialog], [role=alertdialog]').filter({ hasText: 'Unsaved changes' });
      await expect(q).toBeVisible();
      await expect(q.getByRole('button', { name: 'Keep editing' })).toBeVisible();
    }
  },

  // ---- signed out
  { id: 'out-dashboard', kind: 'signed out', title: 'Sample, signed out', path: '/sample-3-2', signedOut: true, setup: (p) => onSample(p) },
  { id: 'out-sign-in', sizes: EDIT_SIZES, kind: 'signed out', title: 'Sign in (opening Settings signed out)', path: '/settings', signedOut: true, scope: '[role=dialog]', setup: async (p) => { await expect(p.getByRole('dialog', { name: 'Sign in' })).toBeVisible(); } }
];
