/**
 * Tests only: GET /api/discovery/categories as a fresh HOPS answers it (the built-in categories,
 * nothing used), for pages whose tests mock the API. Never imported by the app. The Go test
 * TestFrontendCategoryFixtureMatchesBuiltins checks the list row for row against categories.go.
 */
import type { DiscoveryCategoryInfo, DiscoveryCategoryList } from '$lib/utils/api';

const none = { detectors: 0, fingerprints: 0, results: 0, latestResults: 0 };

export const BUILTIN_DISCOVERY_CATEGORIES: DiscoveryCategoryInfo[] = [
  ['ai', 'AI', 'mdi:robot'],
  ['auth', 'Authentication', 'mdi:lock'],
  ['code', 'Code', 'mdi:source-branch'],
  ['documents', 'Documents', 'mdi:file-document'],
  ['downloads', 'Downloads', 'mdi:download'],
  ['iot', 'IoT', 'mdi:chip'],
  ['media', 'Media', 'mdi:play-circle'],
  ['monitoring', 'Monitoring', 'mdi:monitor-dashboard'],
  ['network', 'Network', 'mdi:lan'],
  ['notifications', 'Notifications', 'mdi:bell'],
  ['other', 'Other', 'mdi:application'],
  ['photos', 'Photos', 'mdi:image-multiple'],
  ['automation', 'Smart home', 'mdi:home-automation'],
  ['storage', 'Storage', 'mdi:nas'],
  ['surveillance', 'Surveillance', 'mdi:cctv'],
  ['virtualization', 'Virtualization', 'mdi:server']
].map(([slug, name, icon]) => ({ slug, name, icon, builtin: true, uses: { ...none } }));

/** The list with `extra` of your own categories after the built-ins. */
export function categoryList(extra: Partial<DiscoveryCategoryInfo>[] = []): DiscoveryCategoryList {
  return {
    categories: [
      ...BUILTIN_DISCOVERY_CATEGORIES.map((c) => ({ ...c, uses: { ...c.uses } })),
      ...extra.map((c) => ({ slug: 'x', name: 'X', icon: 'mdi:folder', builtin: false, uses: { ...none }, ...c }))
    ]
  };
}
