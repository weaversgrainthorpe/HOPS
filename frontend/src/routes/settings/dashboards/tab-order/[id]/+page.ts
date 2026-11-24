import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// The Tab order page is gone (Task 147): Tab order is a dialog over the Settings › Dashboards list
// (a row's Tab order button). Its old address (bookmarks, links) goes there, as the old Dashboard
// order page's does. A redirect from load replaces the old address, so Back never returns to it.
export const load: PageLoad = () => {
	redirect(307, '/settings/dashboards');
};
