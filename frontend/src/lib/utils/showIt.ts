import { untrack } from 'svelte';
import { get } from 'svelte/store';
import { goto } from '$app/navigation';
import { page } from '$app/state';
import { config, resolveDashboardRoute, dashboardHref } from '#lib/stores/config.ts';
import { requestReveal, revealRequest, type RevealRequest } from '#lib/stores/reveal.ts';
import { toast } from '#lib/stores/toast.ts';
import { toldWhy } from '#lib/stores/auth.ts';
import { errorReason } from '#lib/utils/errors.ts';

/** Where a tile or folder lives: enough to open its dashboard and reveal it there. */
export interface ShowTarget {
  /** 'tab': `id` and `tabId` are the tab's (switch to it). */
  kind: 'tile' | 'folder' | 'tab';
  id: string;
  dashboardId: string;
  dashboardPath: string;
  dashboardName: string;
  tabId: string;
  /** Folders to open, outermost first. */
  folderIds: string[];
}

/**
 * "Locate" (search, Dead links, Check all links now, Duplicates): the Dashboard switches to the tile's tab, opens the
 * folders on its path in place (outermost first, each inside the last), flips the box to its page, scrolls to it and
 * highlights it. Navigates first when it lives on another dashboard (or we're not on one).
 * `activate` also clicks the tile once shown. `extra.mark` 'copies': new copies (Task 31), marked briefly.
 */
export function showOnDashboard(r: ShowTarget, activate = false, extra: Pick<RevealRequest, 'mark' | 'also'> = {}): void {
  requestReveal({
    dashboardId: r.dashboardId,
    tabId: r.tabId,
    folderIds: r.folderIds,
    tileId: r.id,
    kind: r.kind,
    activate: activate && r.kind === 'tile',
    ...extra
  });
  const cfg = get(config);
  const seg = untrack(() => page.params?.dashboard);
  const here = cfg && seg ? resolveDashboardRoute(seg, cfg) : undefined;
  if (here?.id !== r.dashboardId) {
    goto(dashboardHref(r.dashboardPath)).catch((e) => {
      revealRequest.set(null);
      const what = `Couldn't open "${r.dashboardName}"`;
      toast.error(get(toldWhy) ? `${what}: ${errorReason(e)}` : `${what}. Reload the page and try again.`);
    });
  }
}
