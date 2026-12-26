/** Up, Down, Home and End move between the items of the menu the key was pressed in (rulebook 36), round the ends. */
export function menuKeydown(e: KeyboardEvent): void {
	const items = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[role="menuitem"]')];
	const i = items.indexOf(document.activeElement as HTMLElement);
	const to = e.key === 'ArrowDown' ? (i + 1) % items.length
		: e.key === 'ArrowUp' ? (i - 1 + items.length) % items.length
		: e.key === 'Home' ? 0
		: e.key === 'End' ? items.length - 1
		: -1;
	if (to < 0) return;
	e.preventDefault();
	items[to]?.focus();
}
