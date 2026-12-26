/**
 * The dark page round a dialog (its backdrop) closes the dialog only when BOTH the press and the release were on it.
 * Used on the backdrop element of shared/Modal and of the windows drawn beside it (Search, a tile shown inside HOPS,
 * the "ask each time" window), so all of them close the same way.
 *
 * A press in one place and a release in another give the click to the nearest element holding both: the backdrop. So
 * selecting text in a field and letting go outside the dialog looked like a click on the backdrop, and closed the
 * dialog with everything typed in it.
 */
export function backdropClose(node: HTMLElement, close: () => void): { update: (close: () => void) => void; destroy: () => void } {
	let onClose = close;
	// Whether the press, and the release, of the click under way were on the backdrop itself. A click with neither (a
	// click made by a program, as assistive technology does) counts as plain.
	let pressed = true;
	let released = true;
	const down = (e: Event) => {
		pressed = e.target === node;
		released = true;
	};
	const up = (e: Event) => {
		released = e.target === node;
	};
	const click = (e: Event) => {
		const plain = pressed && released;
		pressed = released = true;
		if (e.target === node && plain) onClose();
	};
	// Capturing: heard whatever a control inside the dialog does with the event.
	node.addEventListener('pointerdown', down, true);
	node.addEventListener('pointerup', up, true);
	node.addEventListener('click', click, true);
	return {
		update(next) {
			onClose = next;
		},
		destroy() {
			node.removeEventListener('pointerdown', down, true);
			node.removeEventListener('pointerup', up, true);
			node.removeEventListener('click', click, true);
		}
	};
}
