import { detectPlatform } from '#lib/helper/computers.ts';

/**
 * Copies text to the clipboard: the Clipboard API where the browser has it and allows it, else
 * (plain http, no secure context, or the API refused) the old hidden-textarea way. Throws when
 * neither works, so the caller can say so — a copy never fails silently.
 */
export async function copyText(text: string): Promise<void> {
	if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
		try {
			await navigator.clipboard.writeText(text);
			return;
		} catch {
			// nsf: allow The browser refused (permission or focus), and the textarea way below may still work on this click.
		}
	}
	const ta = document.createElement('textarea');
	ta.value = text;
	ta.setAttribute('readonly', '');
	ta.style.position = 'fixed';
	ta.style.opacity = '0';
	// Focused as well as selected: Firefox copies only a focused selection. Focus goes back where it
	// was afterwards, so a keyboard user keeps their place after Copy.
	const before = document.activeElement instanceof HTMLElement ? document.activeElement : null;
	document.body.appendChild(ta);
	ta.focus();
	ta.select();
	let ok = false;
	try {
		ok = document.execCommand('copy');
	} catch {
		ok = false;
	} finally {
		ta.remove();
		before?.focus();
	}
	if (!ok) throw new Error('the browser refused');
}

/**
 * The words for a failed copy, one form everywhere: "Couldn't copy the address (the browser
 * refused). Select it and press Ctrl+C." (Cmd+C on a Mac). `what` names the thing copied.
 */
export function copyFailText(what: string, err?: unknown, pronoun = 'it'): string {
	const why = err instanceof Error && err.message ? err.message : 'the browser refused';
	const nav = typeof navigator === 'undefined' ? undefined : navigator;
	const mac = detectPlatform(nav) === 'macos';
	return `Couldn't copy the ${what} (${why}). Select ${pronoun} and press ${mac ? 'Cmd' : 'Ctrl'}+C.`;
}
