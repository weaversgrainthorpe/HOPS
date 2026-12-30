/**
 * Tests only: GET /api/discovery/categories as a fresh HOPS answers it (the built-in categories,
 * nothing used), for pages whose tests mock the API. Never imported by the app. The rows are the
 * server's (discovery.BuiltinCategories), generated into ./generated/discoveryCategories.ts.
 */
import type { ListedDiscoveryCategory, DiscoveryCategoriesAnswer } from '#lib/utils/api.ts';
import { BUILTIN_DISCOVERY_CATEGORY_ROWS } from './generated/discoveryCategories';

const none = { detectors: 0, results: 0 };

export const BUILTIN_DISCOVERY_CATEGORIES: ListedDiscoveryCategory[] = BUILTIN_DISCOVERY_CATEGORY_ROWS.map(([ref, name, icon]) => ({
  ref, name, builtIn: true, icon: { ref: icon }, uses: { ...none }
}));

/** The list with `extra` of your own categories after the built-ins. */
export function categoryList(extra: Partial<ListedDiscoveryCategory>[] = []): DiscoveryCategoriesAnswer {
  return {
    categories: [
      ...BUILTIN_DISCOVERY_CATEGORIES.map((c) => ({ ...c, uses: { ...none } })),
      ...extra.map((c) => ({ ref: 'yours:99', name: 'X', builtIn: false, icon: { ref: 'mdi:folder' }, uses: { ...none }, ...c }))
    ]
  };
}
