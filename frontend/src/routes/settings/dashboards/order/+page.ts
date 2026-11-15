import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// The Dashboard order page is gone: the Settings › Dashboards list orders the dashboards itself.
// Its old address (bookmarks, links) goes there. A redirect from load replaces the old address, so
// Back never returns to it.
export const load: PageLoad = () => {
	redirect(307, '/settings/dashboards');
};
