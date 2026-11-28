/**
 * Tests only: GET /api/discovery/categories as a fresh HOPS answers it (the built-in categories,
 * nothing used), for pages whose tests mock the API. Never imported by the app. The rows are the
 * server's (discovery.BuiltinCategories), generated into ./generated/discoveryCategories.ts.
 */
import type { DiscoveryCategoryInfo, DiscoveryCategoryList } from '$lib/utils/api';
import { BUILTIN_DISCOVERY_CATEGORY_ROWS } from './generated/discoveryCategories';

const none = { detectors: 0, results: 0, latestResults: 0 };

export const BUILTIN_DISCOVERY_CATEGORIES: DiscoveryCategoryInfo[] = BUILTIN_DISCOVERY_CATEGORY_ROWS.map(([slug, name, icon]) => ({ slug, name, icon, builtin: true, uses: { ...none } }));

/** The list with `extra` of your own categories after the built-ins. */
export function categoryList(extra: Partial<DiscoveryCategoryInfo>[] = []): DiscoveryCategoryList {
  return {
    categories: [
      ...BUILTIN_DISCOVERY_CATEGORIES.map((c) => ({ ...c, uses: { ...c.uses } })),
      ...extra.map((c) => ({ slug: 'x', name: 'X', icon: 'mdi:folder', builtin: false, uses: { ...none }, ...c }))
    ]
  };
}
