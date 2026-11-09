import { describe, it, expect, vi, afterEach } from 'vitest';
import { copyText } from './clipboard';

// HOPS over plain http on the LAN has no navigator.clipboard (it needs a secure context): the old
// hidden-textarea copy must be tried then, and when the Clipboard API refuses too. Never silent.
function setClipboard(v: unknown) {
	Object.defineProperty(navigator, 'clipboard', { configurable: true, value: v });
}
function setExec(ok: boolean | 'throw') {
	const fn = vi.fn(() => {
		if (ok === 'throw') throw new Error('not supported');
		return ok;
	});
	Object.defineProperty(document, 'execCommand', { configurable: true, value: fn });
	return fn;
}

afterEach(() => {
	setClipboard(undefined);
	Object.defineProperty(document, 'execCommand', { configurable: true, value: undefined });
});

describe('copyText', () => {
	it('uses the Clipboard API where there is one', async () => {
		const writeText = vi.fn(async () => {});
		setClipboard({ writeText });
		const exec = setExec(true);
		await copyText('abc');
		expect(writeText).toHaveBeenCalledWith('abc');
		expect(exec).not.toHaveBeenCalled();
	});

	it('plain http (no navigator.clipboard): selects a hidden textarea and copies it', async () => {
		setClipboard(undefined);
		let selected = '';
		const exec = vi.fn(() => {
			selected = (document.activeElement as HTMLTextAreaElement | null)?.value ?? document.querySelector('textarea')?.value ?? '';
			return true;
		});
		Object.defineProperty(document, 'execCommand', { configurable: true, value: exec });
		await copyText('chmod +x x && x');
		expect(exec).toHaveBeenCalledWith('copy');
		expect(selected).toBe('chmod +x x && x');
		expect(document.querySelector('textarea')).toBeNull(); // tidied away
	});

	it('the textarea copy takes focus (Firefox copies only a focused selection) and gives it back', async () => {
		setClipboard(undefined);
		const btn = document.createElement('button');
		document.body.appendChild(btn);
		btn.focus();
		let focusedDuringCopy: Element | null = null;
		const exec = vi.fn(() => {
			focusedDuringCopy = document.activeElement;
			return true;
		});
		Object.defineProperty(document, 'execCommand', { configurable: true, value: exec });
		await copyText('abc');
		expect((focusedDuringCopy as HTMLTextAreaElement | null)?.tagName).toBe('TEXTAREA');
		expect(document.activeElement).toBe(btn); // the keyboard user keeps their place
		btn.remove();
	});

	it('the Clipboard API refusing falls back to the textarea copy', async () => {
		setClipboard({ writeText: vi.fn(async () => Promise.reject(new Error('NotAllowedError'))) });
		const exec = setExec(true);
		await copyText('abc');
		expect(exec).toHaveBeenCalledWith('copy');
	});

	it('throws when neither way works', async () => {
		setClipboard(undefined);
		setExec(false);
		await expect(copyText('abc')).rejects.toThrow();
		setExec('throw');
		await expect(copyText('abc')).rejects.toThrow();
		expect(document.querySelector('textarea')).toBeNull();
	});
});
