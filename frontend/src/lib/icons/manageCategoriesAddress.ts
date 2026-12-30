/**
 * `?manage=categories` (owner ruling Task 96): Settings › Icons, Settings › Backgrounds and Settings ›
 * Discovery › Detectors open THE Manage categories dialog when their address asks for it, on load and on
 * a later visit while already on the page (an in-use question's Locate, a picker's ManageLink).
 * `&category=<id>` names a category to mark. Closing the dialog takes the request off the address, so a
 * reload doesn't open it again.
 */
import { onMount } from 'svelte';
import { afterNavigate, goto } from '$app/navigation';
import { page } from '$app/state';
import { toast } from '#lib/stores/toast.ts';
import { errorReason } from '#lib/utils/errors.ts';
import { manageCategoriesRequest } from '#lib/icons/categoryIcon.ts';

/** Call while the page starts: `open(reveal)` runs whenever the address asks for the dialog. */
export function openManageCategoriesFromAddress(open: (reveal: string) => void): void {
	const from = (url: Parameters<typeof manageCategoriesRequest>[0]) => {
		const r = manageCategoriesRequest(url);
		if (r.open) open(r.reveal);
	};
	onMount(() => from(page.url));
	// The first load is onMount's ('enter' is that same load): opened once.
	afterNavigate(({ type, to }) => {
		if (type !== 'enter') from(to?.url);
	});
}

/** After the dialog closes: the same address without the request (replacing it in the history). */
export function clearManageCategoriesAddress(): void {
	const url = new URL(page.url.href);
	if (!url.searchParams.has('manage') && !url.searchParams.has('category')) return;
	url.searchParams.delete('manage');
	url.searchParams.delete('category');
	goto(`${url.pathname}${url.search}${url.hash}`, { replace: true, reset: false }).catch((e) =>
		toast.error(`Couldn't update the page address: ${errorReason(e)}`)
	);
}
