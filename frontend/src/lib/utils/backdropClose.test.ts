import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { backdropClose } from './backdropClose';

// Task 6.5: a dialog closes by a click on the page round it only when both the press and the release were there.
// (The real browser's click after a drag is in tests/prerelease/e2e/dialog-press-and-release.spec.ts.)
describe('backdropClose', () => {
	let back: HTMLElement;
	let field: HTMLElement;
	let close: ReturnType<typeof vi.fn<() => void>>;
	let action: ReturnType<typeof backdropClose>;
	const fire = (el: HTMLElement, type: string) => el.dispatchEvent(new Event(type, { bubbles: true }));
	beforeEach(() => {
		back = document.createElement('div');
		field = back.appendChild(document.createElement('div')).appendChild(document.createElement('input'));
		document.body.append(back);
		close = vi.fn<() => void>();
		action = backdropClose(back, close);
	});
	afterEach(() => {
		action.destroy();
		back.remove();
	});

	it('pressed and let go on the backdrop: closes', () => {
		fire(back, 'pointerdown'); fire(back, 'pointerup'); fire(back, 'click');
		expect(close).toHaveBeenCalledTimes(1);
	});
	it('pressed in a field, let go on the backdrop (the browser gives the click to the backdrop): stays', () => {
		fire(field, 'pointerdown'); fire(back, 'pointerup'); fire(back, 'click');
		expect(close).not.toHaveBeenCalled();
	});
	it('pressed on the backdrop, let go in the dialog: stays', () => {
		fire(back, 'pointerdown'); fire(field, 'pointerup'); fire(back, 'click');
		expect(close).not.toHaveBeenCalled();
	});
	it('the plain click after a drag closes: nothing is remembered from before', () => {
		fire(field, 'pointerdown'); fire(back, 'pointerup'); fire(back, 'click');
		fire(back, 'pointerdown'); fire(back, 'pointerup'); fire(back, 'click');
		expect(close).toHaveBeenCalledTimes(1);
	});
	it('a click inside never closes, and a click with no press (assistive technology) on the backdrop does', () => {
		fire(field, 'click');
		expect(close).not.toHaveBeenCalled();
		fire(back, 'click');
		expect(close).toHaveBeenCalledTimes(1);
	});
	it('follows a new close, and hears nothing once gone', () => {
		const next = vi.fn();
		action.update(next);
		fire(back, 'click');
		expect(next).toHaveBeenCalledTimes(1);
		action.destroy();
		fire(back, 'click');
		expect(next).toHaveBeenCalledTimes(1);
		expect(close).not.toHaveBeenCalled();
	});
});
