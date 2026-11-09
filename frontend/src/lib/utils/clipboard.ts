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
			// Refused (permission, focus): the textarea way below may still work on this click.
		}
	}
	const ta = document.createElement('textarea');
	ta.value = text;
	ta.setAttribute('readonly', '');
	ta.style.position = 'fixed';
	ta.style.opacity = '0';
	document.body.appendChild(ta);
	ta.select();
	let ok = false;
	try {
		ok = document.execCommand('copy');
	} catch {
		ok = false;
	} finally {
		ta.remove();
	}
	if (!ok) throw new Error('the browser refused');
}
