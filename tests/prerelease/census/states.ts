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

import { expect, type Page, type Route } from '@playwright/test';
import { startScan } from '../helpers';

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
  /** At phone width set the state up again from the start instead of resizing the open state. */
  redoAtPhone?: boolean;
  /** When resizing to phone width closes the state (menus close on resize), this reopens it in the
   *  same page. Without it, the state is set up again from `path`. */
  atPhone?: (page: Page) => Promise<void>;
  /** Screenshot the whole page height (long pages). Default true for pages, false otherwise. */
  fullPage?: boolean;
}

export const DEFAULT_SCOPE: Partial<Record<Kind, string>> = {
  dialog: '[role=dialog], [role=alertdialog]',
  question: '[role=dialog], [role=alertdialog]',
  menu: '[role=menu]',
  toast: '.toast'
};

// ---------------------------------------------------------------- helpers for setups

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

async function contextMenuOn(page: Page, name: string) {
  const target = page.locator('.tab-canvas [data-node-id]', { hasText: name }).first();
  await target.click({ button: 'right', position: { x: 12, y: 12 } });
  await expect(page.getByRole('menu')).toBeVisible();
}

async function editNode(page: Page, name: string) {
  await editMode(page);
  await contextMenuOn(page, name);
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
  const d = cfg.dashboards.find((x: { path: string }) => x.path === '/sample');
  if (!d) throw new Error('the seeded Sample dashboard is missing');
  return d.id;
}

// ---------------------------------------------------------------- the states

export const STATES: CensusState[] = [
  // ---- dashboards
  { id: 'dash-home', kind: 'dashboard', title: 'Sample, Home tab', path: '/sample', setup: (p) => onSample(p) },
  { id: 'dash-folders', kind: 'dashboard', title: 'Sample, Folders tab', path: '/sample', setup: (p) => onSample(p, 'Folders') },
  { id: 'dash-shapes', kind: 'dashboard', title: 'Sample, Shapes tab', path: '/sample', setup: (p) => onSample(p, 'Shapes') },
  {
    id: 'dash-folder-open', kind: 'dashboard', title: 'Sample, a folder opened in place', path: '/sample',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: /^More to watch, folder/ }).click(); await settled(p, 600); }
  },
  { id: 'dash-edit', kind: 'dashboard', title: 'Sample in edit mode', path: '/sample', setup: editMode },
  {
    id: 'dash-not-found', kind: 'other page', title: 'A dashboard address that does not exist', path: '/no-such-dashboard',
    setup: (p) => settled(p, 1200)
  },

  // ---- dashboard dialogs
  { id: 'dlg-tile-edit', kind: 'dialog', title: 'Edit tile', path: '/sample', setup: (p) => editNode(p, 'Containers') },
  { id: 'dlg-folder-edit', kind: 'dialog', title: 'Edit folder', path: '/sample', setup: (p) => editNode(p, 'Network') },
  {
    id: 'dlg-tab-edit', kind: 'dialog', title: 'Edit tab', path: '/sample',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Edit Home tab' }).click({ force: true }); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-add-tile', kind: 'dialog', title: 'New tile', path: '/sample',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Add tile' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-add-folder', kind: 'dialog', title: 'New folder', path: '/sample',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Add folder' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-add-tab', kind: 'dialog', title: 'New tab', path: '/sample',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Add tab' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  ...(['Name', 'Header', 'Background', 'Settings'] as const).map((t): CensusState => ({
    id: `dlg-dashboard-edit-${t.toLowerCase()}`, kind: 'dialog', title: `Edit dashboard, ${t}`, path: '/sample',
    setup: async (p) => {
      await editMode(p);
      await p.getByRole('button', { name: 'Edit dashboard' }).click();
      await expect(p.getByRole('dialog')).toBeVisible();
      if (t !== 'Name') await dialogTab(p, t);
    }
  })),
  {
    id: 'dlg-move-copy', kind: 'dialog', title: 'Move or copy to…', path: '/sample',
    setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Containers'); await p.getByRole('menuitem', { name: 'Move or copy to…' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'dlg-icon-edit', kind: 'dialog', title: 'Edit icon (from the tile dialog)', path: '/sample',
    setup: async (p) => { await editNode(p, 'Containers'); await p.getByRole('dialog').getByRole('button', { name: /Edit icon/ }).first().click(); await expect(p.getByRole('dialog')).toHaveCount(2); }
  },
  {
    id: 'dlg-icon-picker', kind: 'dialog', title: 'Icon picker (from Edit icon)', path: '/sample',
    setup: async (p) => {
      await editNode(p, 'Containers');
      await p.getByRole('dialog').getByRole('button', { name: /Edit icon/ }).first().click();
      await expect(p.getByRole('dialog')).toHaveCount(2);
      await p.getByRole('dialog').last().getByRole('button', { name: /Choose|Browse|library/i }).first().click();
      await expect(p.getByRole('dialog')).toHaveCount(3);
      await settled(p, 800);
    }
  },
  {
    id: 'q-discard', kind: 'question', title: 'Discard unsaved changes?', path: '/sample',
    setup: async (p) => {
      await editMode(p);
      await contextMenuOn(p, 'Containers');
      await p.getByRole('menuitem', { name: 'Duplicate' }).click();
      await settled(p);
      await p.getByRole('button', { name: 'Discard' }).click();
      await expect(p.locator('[role=dialog], [role=alertdialog]')).toBeVisible();
    }
  },
  {
    id: 'q-delete-tile', kind: 'question', title: 'Delete a tile? (from the tile dialog)', path: '/sample',
    setup: async (p) => {
      await editNode(p, 'Containers');
      await p.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
      await settled(p);
    }
  },

  // ---- navbar dialogs, menus and pop-ups
  { id: 'dlg-theme', kind: 'dialog', title: 'Theme settings', path: '/sample', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Theme settings' }).click(); } },
  { id: 'dlg-help', kind: 'dialog', title: 'Help', path: '/sample', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Help' }).click(); } },
  { id: 'dlg-about', kind: 'dialog', title: 'About HOPS', path: '/sample', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: /^About HOPS/ }).click(); } },
  { id: 'dlg-search', kind: 'dialog', title: 'Search', path: '/sample', setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Search', exact: true }).click(); await p.keyboard.type('a'); await settled(p, 500); } },
  {
    id: 'nomatch-search', kind: 'empty or no match', title: 'Search, nothing matches', path: '/sample', scope: '[role=dialog]',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Search', exact: true }).click(); await p.keyboard.type('zzqqxx'); await settled(p, 500); }
  },
  {
    id: 'dlg-export', kind: 'dialog', title: 'Export dashboards', path: '/sample',
    setup: async (p) => { await editMode(p); await p.getByRole('button', { name: 'Export dashboards' }).click(); }
  },
  {
    id: 'menu-switcher', kind: 'menu', title: 'Dashboard switcher', path: '/sample',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: /switch dashboard/ }).click(); }
  },
  { id: 'menu-tile', kind: 'menu', title: 'Tile menu (edit mode)', path: '/sample', setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Containers'); }, atPhone: (p) => contextMenuOn(p, 'Containers') },
  { id: 'menu-folder', kind: 'menu', title: 'Folder menu (edit mode)', path: '/sample', setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Infrastructure'); }, atPhone: (p) => contextMenuOn(p, 'Infrastructure') },
  {
    id: 'menu-tile-size', kind: 'menu', title: 'Tile menu, Size sub-menu', path: '/sample',
    setup: async (p) => { await editMode(p); await contextMenuOn(p, 'Containers'); await p.getByRole('menuitem', { name: /^Size/ }).click(); await settled(p); },
    atPhone: async (p) => { await contextMenuOn(p, 'Containers'); await p.getByRole('menuitem', { name: /^Size/ }).click(); await settled(p); }
  },
  {
    id: 'menu-tab', kind: 'menu', title: 'Tab menu (edit mode)', path: '/sample',
    setup: async (p) => { await editMode(p); await p.getByRole('tab', { name: 'Switch to Home tab' }).click({ button: 'right' }); await expect(p.getByRole('menu')).toBeVisible(); },
    atPhone: async (p) => { await p.getByRole('tab', { name: 'Switch to Home tab' }).click({ button: 'right' }); await expect(p.getByRole('menu')).toBeVisible(); }
  },
  {
    id: 'pop-hover-card', kind: 'pop-up', title: 'Hover card on a tile', path: '/sample', scope: '.hover-card',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Open Router' }).hover(); await expect(p.locator('.hover-card')).toBeVisible(); await settled(p, 400); }
  },
  {
    id: 'pop-backend', kind: 'pop-up', title: 'Connection status tip', path: '/sample', scope: '[role=tooltip]',
    setup: async (p) => { await onSample(p); await p.getByRole('button', { name: 'Connected to HOPS' }).click(); }
  },

  // ---- Settings pages
  { id: 'set-dashboards', kind: 'settings page', title: 'Settings › Dashboards', path: '/settings/dashboards', setup: settingsReady },
  {
    id: 'set-dashboards-new', kind: 'settings page', title: 'Settings › Dashboards, New dashboard form', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'New dashboard' }).click(); await settled(p); }
  },
  { id: 'set-add-to-hops', kind: 'settings page', title: 'Settings › Dashboards › Add to HOPS bookmark', path: '/settings/dashboards/add-to-hops', setup: settingsReady },
  { id: 'set-dead-links', kind: 'settings page', title: 'Settings › Dashboards › Dead links', path: '/settings/dashboards/dead-links', setup: settingsReady },
  { id: 'set-duplicates', kind: 'settings page', title: 'Settings › Dashboards › Duplicates', path: '/settings/dashboards/duplicates', setup: settingsReady },
  { id: 'set-blocked', kind: 'settings page', title: 'Settings › Dashboards › Blocked status checks', path: '/settings/dashboards/blocked-status-checks', setup: settingsReady },
  {
    id: 'set-tab-order', kind: 'settings page', title: 'Settings › Dashboards › Tab order', path: '/settings/dashboards',
    setup: async (p) => { await p.goto(`/settings/dashboards/tab-order/${await sampleId(p)}`); await settingsReady(p); }
  },
  { id: 'set-icons', kind: 'settings page', title: 'Settings › Icons', path: '/settings/icons', setup: settingsReady },
  { id: 'set-backgrounds', kind: 'settings page', title: 'Settings › Backgrounds', path: '/settings/backgrounds', setup: settingsReady },
  { id: 'set-global', kind: 'settings page', title: 'Settings › Global settings', path: '/settings/global', setup: settingsReady },
  {
    id: 'set-global-advanced', kind: 'settings page', title: 'Settings › Global settings, advanced settings shown', path: '/settings/global',
    setup: async (p) => { await settingsReady(p); for (const b of await p.getByRole('button', { name: /^Show the \d+ advanced/ }).all()) await b.click(); await settled(p); }
  },
  { id: 'set-discovery', kind: 'settings page', title: 'Settings › Discovery (no scans yet)', path: '/settings/discovery', setup: settingsReady },
  { id: 'set-discovery-new', kind: 'settings page', title: 'Settings › Discovery › New discovery scan', path: '/settings/discovery/new', setup: settingsReady },
  {
    id: 'set-discovery-results', kind: 'settings page', title: 'Settings › Discovery › Scan results (a stopped loopback scan)', path: '/settings/discovery',
    setup: async (p) => { const id = await startScan(p); await p.goto(`/settings/discovery/${id}`); await settingsReady(p); await settled(p, 600); }
  },
  { id: 'set-detectors', kind: 'settings page', title: 'Settings › Discovery › Detectors', path: '/settings/discovery/detectors', setup: settingsReady },
  { id: 'set-fingerprints', kind: 'settings page', title: 'Settings › Discovery › Icon fingerprints', path: '/settings/discovery/fingerprints', setup: settingsReady },
  { id: 'set-diagnostics', kind: 'settings page', title: 'Settings › Discovery › Diagnostics', path: '/settings/discovery/diagnostics', setup: settingsReady },
  { id: 'set-helpers', kind: 'settings page', title: 'Settings › HOPS helpers', path: '/settings/helpers', setup: settingsReady },
  { id: 'set-backups', kind: 'settings page', title: 'Settings › Backups', path: '/settings/backups', setup: settingsReady },
  { id: 'set-logs', kind: 'settings page', title: 'Settings › Logs', path: '/settings/logs', setup: settingsReady },
  { id: 'set-password', kind: 'settings page', title: 'Settings › Password', path: '/settings/password', setup: settingsReady },
  { id: 'set-reset', kind: 'settings page', title: 'Settings › Factory reset', path: '/settings/reset', setup: settingsReady },
  { id: 'page-add', kind: 'other page', title: 'Add to HOPS', path: '/add?url=https%3A%2F%2Fcensus.example.lan%2F&title=Census%20page', setup: (p) => settled(p, 1200) },

  // ---- Settings dialogs and questions
  {
    id: 'dlg-import', kind: 'dialog', title: 'Import dashboards', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Import', exact: true }).click(); }
  },
  {
    id: 'dlg-qr', kind: 'dialog', title: 'QR code', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Show QR code for Sample' }).click(); await settled(p, 600); }
  },
  {
    id: 'dlg-dashboard-edit-settings-page', kind: 'dialog', title: 'Edit dashboard (from Settings › Dashboards)', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Edit dashboard Sample' }).click(); await expect(p.getByRole('dialog')).toBeVisible(); }
  },
  {
    id: 'q-delete-dashboard', kind: 'question', title: 'Delete "Sample"?', path: '/settings/dashboards',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Delete Sample' }).click(); }
  },
  {
    id: 'set-icons-from-address', kind: 'settings page', title: 'Settings › Icons, From address panel', path: '/settings/icons',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'From address' }).click(); }
  },
  {
    id: 'pop-preview-thumb', kind: 'pop-up', title: 'Icon preview pop-up (Settings › Icons)', path: '/settings/icons', scope: '[role=tooltip]',
    setup: async (p) => { await settingsReady(p); await p.locator('button.preview-thumb').first().hover(); await expect(p.locator('[role=tooltip]').first()).toBeVisible(); await settled(p, 400); }
  },
  {
    id: 'dlg-background-edit', kind: 'dialog', title: 'Background of a place (from Settings › Backgrounds)', path: '/settings/backgrounds',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Edit Sample › Home/ }).first().click(); await expect(p.getByRole('dialog')).toBeVisible(); await settled(p, 600); }
  },
  {
    id: 'q-restart', kind: 'question', title: 'Restart HOPS?', path: '/settings/global',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Restart HOPS' }).first().click(); }
  },
  {
    id: 'dlg-detector-new', kind: 'dialog', title: 'Add detector', path: '/settings/discovery/detectors',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Add detector' }).click(); }
  },
  {
    id: 'dlg-detector-edit', kind: 'dialog', title: 'Edit a built-in detector', path: '/settings/discovery/detectors',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Edit AdGuard Home' }).click(); }
  },
  {
    id: 'dlg-category-icon', kind: 'dialog', title: "Choose a new category's icon (Detectors)", path: '/settings/discovery/detectors',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: "Choose the new category's icon" }).click(); await settled(p, 800); }
  },
  {
    id: 'dlg-fingerprint-new', kind: 'dialog', title: 'Add fingerprint', path: '/settings/discovery/fingerprints',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Add fingerprint' }).click(); }
  },
  {
    id: 'set-helpers-add', kind: 'settings page', title: 'Settings › HOPS helpers, Add a computer', path: '/settings/helpers',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Add a computer' }).click(); await settled(p, 600); }
  },
  {
    id: 'q-restore-backup', kind: 'question', title: 'Restore a backup?', path: '/settings/backups',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Restore / }).first().click(); }
  },
  {
    id: 'q-delete-backup', kind: 'question', title: 'Delete a backup?', path: '/settings/backups',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Delete hops-backup/ }).first().click(); }
  },
  {
    id: 'q-factory-reset', kind: 'question', title: 'Factory reset?', path: '/settings/reset',
    setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: 'Factory reset' }).click(); }
  },

  // ---- toasts
  {
    id: 'toast-success', kind: 'toast', title: 'Toast: done (Copied)', path: '/settings/icons',
    setup: async (p) => {
      await p.context().grantPermissions(['clipboard-read', 'clipboard-write']);
      await settingsReady(p);
      await p.getByRole('button', { name: /^Copy name / }).first().click();
      await expect(p.locator('.toast')).toBeVisible();
    }
  },
  {
    id: 'toast-error', kind: 'toast', title: "Toast: couldn't (the dashboard is being edited elsewhere)", path: '/sample',
    setup: async (p) => {
      // Another browser holds the edit lease: a second context enters edit mode first.
      const other = await p.context().browser()!.newContext({ storageState: await p.context().storageState() });
      const q = await other.newPage();
      try {
        await q.goto(new URL('/sample', p.url()).toString());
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
  { id: 'nomatch-icons', kind: 'empty or no match', title: 'Settings › Icons, nothing matches', path: '/settings/icons', setup: async (p) => { await settingsReady(p); await search(p, 'zzqqxx'); } },
  { id: 'nomatch-backgrounds', kind: 'empty or no match', title: 'Settings › Backgrounds, nothing matches', path: '/settings/backgrounds', setup: async (p) => { await settingsReady(p); await search(p, 'zzqqxx'); } },
  { id: 'nomatch-detectors', kind: 'empty or no match', title: 'Detectors, Yours (none yet)', path: '/settings/discovery/detectors', setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Yours/ }).first().click(); await settled(p); } },
  { id: 'empty-fingerprints', kind: 'empty or no match', title: 'Icon fingerprints, Imported (none yet)', path: '/settings/discovery/fingerprints', setup: async (p) => { await settingsReady(p); await p.getByRole('button', { name: /^Imported/ }).first().click(); await settled(p); } },

  // ---- load errors (the read is made to fail in the browser; the server is untouched)
  { id: 'err-icons', kind: 'load error', title: "Settings › Icons, couldn't load", path: '/settings/icons', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/icons(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-backgrounds', kind: 'load error', title: "Settings › Backgrounds, couldn't load", path: '/settings/backgrounds', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/backgrounds(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-global', kind: 'load error', title: "Settings › Global settings, couldn't load", path: '/settings/global', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/settings(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-discovery', kind: 'load error', title: "Settings › Discovery, couldn't load", path: '/settings/discovery', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/discovery\/scans(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-detectors', kind: 'load error', title: "Detectors, couldn't load", path: '/settings/discovery/detectors', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/discovery\/detectors(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-helpers', kind: 'load error', title: "Settings › HOPS helpers, couldn't load", path: '/settings/helpers', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/helpers(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-backups', kind: 'load error', title: "Settings › Backups, couldn't load", path: '/settings/backups', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/backups(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-logs', kind: 'load error', title: "Settings › Logs, couldn't load", path: '/settings/logs', ready: '.alert-error', setup: async (p) => { await fail(p, /\/api\/logs(\?|$)/); await p.reload(); await settingsReady(p); } },
  { id: 'err-dashboard', kind: 'load error', title: "Dashboard, couldn't load (the configuration read fails)", path: '/sample', ready: 'button:has-text("Retry")', setup: async (p) => { await fail(p, /\/api\/config(\?|$)/); await p.reload(); await settled(p, 1500); } },

  // ---- signed out
  { id: 'out-dashboard', kind: 'signed out', title: 'Sample, signed out', path: '/sample', signedOut: true, setup: (p) => onSample(p) },
  { id: 'out-sign-in', kind: 'signed out', title: 'Sign in (opening Settings signed out)', path: '/settings', signedOut: true, scope: '[role=dialog]', setup: async (p) => { await expect(p.getByRole('dialog', { name: 'Sign in' })).toBeVisible(); } }
];
