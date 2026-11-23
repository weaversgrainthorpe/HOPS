// The screen census (Task 79). One test per state per theme: the state is reached at its first size
// (1280×800 for most), measured and photographed, then shown at its second size (resized, or set up
// again where the state says so) and measured and photographed again. The second size is 375×740 (a
// phone) unless the state needs editing or Settings, which need a window at least 720 px wide (Task
// 109): those are shown at 720×740, and the "make this window wider" messages have states of their own
// at 600 and 375 px (paths.ts, states.ts). Each test writes census-out/data/<state>__<theme>.json;
// globalTeardown.ts turns them into the report and the gallery.
//
// Only the harness's own HOPS is visited (playwright.census.config.ts starts it). Every browser
// request to any other host is refused and counted, so nothing here can reach the network.

import * as fs from 'node:fs';
import * as path from 'node:path';
import type { Page } from '@playwright/test';
import { test } from '../e2e/fixtures';
import { releaseEditLeases } from '../helpers';
import { collectInPage, type CollectResult } from './collect';
import { RULEBOOK } from './rulebook-map';
import { DEFAULT_SCOPE, STATES, sizesOf, type CensusState } from './states';
import { AUTH_FILE, DATA_DIR, PHONE, SHOTS_DIR, THEMES, type Capture, type StateRecord, shotName } from './paths';

const LOCAL_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]']);

function expectations(size: string): Record<string, Record<string, string>> {
  const out: Record<string, Record<string, string>> = {};
  for (const [role, r] of Object.entries(RULEBOOK)) out[role] = { ...r.expect, ...(size === 'phone' ? r.phone ?? {} : {}) };
  return out;
}

async function reach(page: Page, s: CensusState) {
  await page.goto(s.path);
  if (s.setup) await s.setup(page);
}

/** A failure's first line and, where Playwright gives them, the locator and what it waited for: enough
 *  to tell which step of a setup failed (its colour codes taken out). */
function whatFailed(message: string): string {
  // eslint-disable-next-line no-control-regex
  const lines = message.replace(/\x1b\[[0-9;]*m/g, '').split('\n').map((l) => l.trim()).filter(Boolean);
  const detail = lines.slice(1).filter((l) => /^(Locator|Expected|Received|- waiting for|- locator resolved|- element is)/.test(l)).slice(0, 3);
  return [lines[0], ...detail].join(' / ');
}

function scopeOf(s: CensusState): string | null {
  return s.scope ?? DEFAULT_SCOPE[s.kind] ?? null;
}

async function isReady(page: Page, s: CensusState): Promise<boolean> {
  const sel = s.ready ?? scopeOf(s) ?? 'body';
  return page
    .locator(sel)
    .last()
    .isVisible()
    .catch(() => false);
}

for (const s of STATES) {
  for (const theme of THEMES) {
    test(`${s.id} · ${theme.id}`, async ({ browser, baseURL }) => {
      const ctx = await browser.newContext({
        baseURL,
        storageState: s.signedOut ? undefined : AUTH_FILE,
        viewport: { width: sizesOf(s)[0].width, height: sizesOf(s)[0].height },
        reducedMotion: 'reduce',
        serviceWorkers: 'block'
      });
      const blocked: string[] = [];
      const stubbed: string[] = [];
      await ctx.route(
        (url) => !LOCAL_HOSTS.has(url.hostname) && /^(https?|wss?):$/.test(url.protocol),
        (route) => {
          const url = new URL(route.request().url());
          // A state's own fake host (an "inside HOPS" frame) is answered here, never contacted.
          if (s.fakeHosts?.test(url.hostname)) {
            stubbed.push(url.href);
            return route.fulfill({
              status: 200,
              contentType: 'text/html',
              body: `<!doctype html><title>Census stub</title><body style="font:16px system-ui;padding:2rem"><h1>Census stub page</h1><p>${url.hostname} was answered by the census in the browser; nothing was contacted.</p></body>`
            });
          }
          blocked.push(url.href);
          return route.abort('blockedbyclient');
        }
      );
      await ctx.addInitScript(
        ([mode, preset]) => {
          try {
            localStorage.setItem('hops_theme', mode);
            localStorage.setItem('hops_theme_preset', preset);
          } catch {
            /* a sandboxed frame: the census only measures the top page */
          }
        },
        [theme.mode, theme.preset]
      );
      const page = await ctx.newPage();
      const pageErrors: string[] = [];
      page.on('pageerror', (e) => pageErrors.push(e.message.split('\n')[0]));
      const record: StateRecord = {
        state: { id: s.id, kind: s.kind, title: s.title, path: s.path },
        theme: theme.id,
        captures: [],
        blocked,
        stubbed,
        pageErrors
      };
      const started = Date.now();
      try {
        let reached = false;
        for (const size of sizesOf(s)) {
          const cap: Capture = { size: size.id, ok: false, shot: shotName(s.id, theme.id, size.id) };
          try {
            if (!reached || s.redoAtPhone) {
              await page.setViewportSize({ width: size.width, height: size.height });
              await reach(page, s);
              reached = true;
            } else {
              await page.setViewportSize({ width: size.width, height: size.height });
              await page.waitForTimeout(400);
              if (!(await isReady(page, s))) {
                if (s.atPhone) {
                  cap.note = 'the state closed when the window was resized, so it was reopened at this size';
                  await s.atPhone(page);
                } else {
                  cap.note = 'the state closed when the window was resized, so it was set up again at this size';
                  await reach(page, s);
                }
              }
            }
            await page.waitForTimeout(250);
            if (!(await isReady(page, s))) throw new Error(`not reached: "${s.ready ?? scopeOf(s) ?? 'body'}" is not visible`);
            const result: CollectResult = await page.evaluate(collectInPage, { scope: scopeOf(s), expect: expectations(size.id), hoverCapable: size.id !== PHONE.id });
            if (!result.scopeFound) throw new Error(`nothing to measure: "${result.scopeSelector}" is not visible`);
            cap.result = result;
            cap.ok = true;
          } catch (e) {
            cap.error = e instanceof Error ? whatFailed(e.message) : String(e);
          }
          try {
            const full = s.fullPage ?? (s.kind === 'settings page' || s.kind === 'other page');
            await page.screenshot({ path: path.join(SHOTS_DIR, cap.shot), fullPage: full, animations: 'disabled', caret: 'hide', timeout: 15_000 });
          } catch (e) {
            cap.shotError = e instanceof Error ? e.message.split('\n')[0] : String(e);
          }
          record.captures.push(cap);
        }
      } finally {
        record.ms = Date.now() - started;
        fs.writeFileSync(path.join(DATA_DIR, `${s.id}__${theme.id}.json`), JSON.stringify(record));
        for (const p of ctx.pages()) await releaseEditLeases(p).catch((e) => console.error(`!! census: couldn't release an edit lease after ${s.id}: ${e}`));
        await ctx.close();
      }
      const failed = record.captures.filter((c) => !c.ok);
      if (failed.length) throw new Error(`${s.id} · ${theme.id}: ${failed.map((c) => `${c.size}: ${c.error}`).join('; ')}`);
    });
  }
}
