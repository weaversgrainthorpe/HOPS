/**
 * The words of the delete questions shared by icons, background pictures and helper computers
 * (IconManageDialogs, BackgroundDeleteDialogs, InUseDeleteDialog, Settings › HOPS helpers' Remove from
 * HOPS), so all say the same thing.
 */

/** Not used anywhere: the confirm's sentence. `places` names what could use it ("dashboard, tab or folder"). */
export function unusedDeleteText(places: string): string {
	return `No ${places} uses it. This can't be undone.`;
}

/**
 * Where it is used couldn't be read: the confirm says so and why. The server checks again as it
 * deletes and refuses if it is in use (then the in-use question opens with the places).
 */
export function uncheckedDeleteText(why: string, doing = 'deleting'): string {
	return `Where it is used couldn't be checked${why ? ` (${why})` : ''}, so HOPS checks before ${doing} and stops if it is in use. This can't be undone.`;
}

/** Said first in the in-use question when the server refused a delete the list said was safe. */
export const PUT_TO_USE_SINCE = 'It has been put to use since this list was read.';
