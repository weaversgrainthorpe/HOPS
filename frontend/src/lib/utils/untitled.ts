/**
 * The one word for a thing with no name, in everything a reader sees: the same as the server's import and upgrade
 * lines (review 3.6c list r13, R13-5; tenet 12).
 */
export const UNTITLED = 'Untitled';

/** A name as shown: the name, or "Untitled" when it is missing or blank. */
export function named(s: string | null | undefined): string {
	return s && s.trim() ? s : UNTITLED;
}
