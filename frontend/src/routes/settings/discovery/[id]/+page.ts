import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// HOPS keeps one scan, the latest, and Settings › Discovery shows it itself (phase 3.7c): an old scan's address
// (/settings/discovery/42, /settings/discovery/latest; bookmarks, links) goes there, as the old Tab order page's does.
// A redirect from load replaces the old address, so Back never returns to it.
export const load: PageLoad = () => {
	redirect(307, '/settings/discovery');
};
