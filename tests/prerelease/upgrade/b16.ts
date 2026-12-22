// The upgrade proof's B16 (Task 5.B1b part 0): a tab with no items says "No tiles yet." (Task 5.A8c U1), where 3.1
// drew nothing there. Shared by upgrade.spec.ts and any check of the rule itself, so the selector, the stylesheet
// that undoes it and the in-page check are written once. Pure code: no Playwright, no node.

/** The empty tab's line, as TabCanvas draws it: a direct child of the tab's canvas. */
export const EMPTY_TAB_LINE = '[data-testid="empty-tab"]';

/** The canvas of one tab, by its id. */
export const tabCanvas = (tabId: string) => `.tab-canvas[data-tab-id=${JSON.stringify(tabId)}]`;

/**
 * The restored pass's stylesheet for one empty tab: it hides exactly that tab's line and nothing else, so the tab
 * must then draw as 3.1 drew it (a canvas with no height: no pixels, the same box). Anything else drawn on an
 * empty tab keeps the canvas tall and fails the proof.
 */
export const b16Css = (tabId: string) => `${tabCanvas(tabId)}>${EMPTY_TAB_LINE}{display:none !important}`;

/**
 * Runs in the page (self-contained: Playwright sends it as text, so it may use nothing from outside). Is the tab's
 * line drawn, and is it the only thing in the tab's canvas that paints? `found` is false when the line isn't there
 * (the proof then fails: every listed item must be seen); `ok` is false when the line takes no room or something
 * else in the canvas paints, each named in `detail`.
 */
export function emptyTabDrawn(arg: { canvas: string; line: string }): { found: boolean; ok: boolean; detail: string } {
	const canvas = document.querySelector(arg.canvas);
	const line = canvas?.querySelector(`:scope > ${arg.line}`);
	if (!canvas || !line) return { found: false, ok: false, detail: '' };
	const paints = (e: Element) => {
		const r = e.getBoundingClientRect();
		return r.width > 0 && r.height > 0;
	};
	if (!paints(line)) return { found: true, ok: false, detail: 'its line takes no room' };
	const name = (e: Element) => {
		const cls = [...e.classList].slice(0, 2).map((c) => `.${c}`).join('');
		const words = ((e as HTMLElement).innerText ?? e.textContent ?? '').replace(/\s+/g, ' ').trim().slice(0, 40);
		return `<${e.tagName.toLowerCase()}${cls}>${words ? ` "${words}"` : ''}`;
	};
	const others = [...canvas.querySelectorAll('*')].filter((e) => e !== line && !line.contains(e) && !e.contains(line) && paints(e));
	return others.length
		? { found: true, ok: false, detail: `besides its line, the tab draws ${others.slice(0, 5).map(name).join(', ')}${others.length > 5 ? ` and ${others.length - 5} more` : ''}` }
		: { found: true, ok: true, detail: '' };
}
