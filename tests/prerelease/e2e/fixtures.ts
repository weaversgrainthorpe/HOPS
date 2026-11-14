import { test as base, expect, type Browser, type BrowserContext } from '@playwright/test';
import { releaseEditLeases } from '../helpers';

export * from '@playwright/test';

/**
 * The suite's `test`. Entering edit mode takes a server-side edit lease, and Playwright closes a
 * page without its "pagehide" release, so a test that ends in edit mode would keep the lease for
 * up to 2 minutes and the next test editing the same dashboard would be refused ("being edited in
 * another browser"). This auto fixture releases every lease after every test: the default context's
 * pages and the pages of any extra context the test opened with browser.newContext().
 *
 * A failed release is logged loudly (it is a visible warning in the run output) but never fails a
 * passing test, since the lease also expires by itself.
 */
export const test = base.extend<{ releaseLeases: void }>({
  releaseLeases: [
    async ({ browser, context }, use, testInfo) => {
      const opened: BrowserContext[] = [];
      const b = browser as Browser;
      const original = b.newContext.bind(b);
      b.newContext = (async (...args: Parameters<Browser['newContext']>) => {
        const ctx = await original(...args);
        opened.push(ctx);
        return ctx;
      }) as Browser['newContext'];
      try {
        await use();
      } finally {
        b.newContext = original;
        for (const ctx of [context, ...opened]) {
          for (const p of ctx.pages()) {
            try {
              await releaseEditLeases(p);
            } catch (err) {
              console.error(`!! RELEASE EDIT LEASES FAILED after "${testInfo.title}" (${testInfo.file}): ${err instanceof Error ? err.message : String(err)}`);
            }
          }
        }
      }
    },
    { auto: true }
  ]
});

export { expect };
