import { describe, it, expect, afterEach } from 'vitest';
// The upgrade proof's B16 (an empty tab's "No tiles yet." line; tests/prerelease/upgrade/upgrade.spec.ts runs it on the
// real pages, which needs the old and new release binaries): its check and stylesheet, proved here on a page whose
// boxes are given by hand (jsdom draws nothing).
import { EMPTY_TAB_LINE, b16Css, emptyTabDrawn, tabCanvas } from '../../../../tests/prerelease/upgrade/b16';

/** Gives an element a drawn box of w x h (jsdom's are all 0 x 0). */
function sized<T extends Element>(e: T, w: number, h: number): T {
	e.getBoundingClientRect = () => ({ x: 0, y: 0, left: 0, top: 0, width: w, height: h, right: w, bottom: h, toJSON: () => ({}) }) as DOMRect;
	return e;
}

/** A tab's canvas as TabCanvas draws an empty tab: an empty item grid, then the line (its picture and words). */
function emptyTab(id = 't-empty') {
	const canvas = sized(document.createElement('div'), 1200, 120);
	canvas.className = 'tab-canvas';
	canvas.dataset.tabId = id;
	const grid = sized(document.createElement('div'), 1200, 0);
	grid.className = 'container-view';
	const line = sized(document.createElement('div'), 1200, 120);
	line.className = 'empty-state';
	line.dataset.testid = 'empty-tab';
	line.append(sized(document.createElementNS('http://www.w3.org/2000/svg', 'svg'), 48, 48), sized(document.createElement('p'), 600, 20));
	canvas.append(grid, line);
	document.body.append(canvas);
	return { canvas, grid, line };
}

const check = (id = 't-empty') => emptyTabDrawn({ canvas: tabCanvas(id), line: EMPTY_TAB_LINE });

afterEach(() => document.body.replaceChildren());

describe('B16: an empty tab draws its "No tiles yet." line and nothing else', () => {
	it('passes a tab that draws only its line', () => {
		emptyTab();
		expect(check()).toEqual({ found: true, ok: true, detail: '' });
	});

	it('fails a tab that draws something else beside its line (the planted breach)', () => {
		const { canvas } = emptyTab();
		const extra = sized(document.createElement('div'), 300, 40);
		extra.className = 'planted';
		extra.textContent = 'Something else';
		canvas.append(extra);
		const got = check();
		expect(got.found).toBe(true);
		expect(got.ok).toBe(false);
		expect(got.detail).toContain('besides its line, the tab draws <div.planted> "Something else"');
	});

	it('fails something else drawn inside the empty item grid too', () => {
		const { grid } = emptyTab();
		grid.append(sized(document.createElement('span'), 10, 10));
		expect(check().ok).toBe(false);
	});

	it('is not found when the tab has no line, so the proof fails (every listed tab must be seen)', () => {
		const { line } = emptyTab();
		line.remove();
		expect(check().found).toBe(false);
	});

	it('fails a line that takes no room', () => {
		const { line } = emptyTab();
		sized(line, 1200, 0);
		expect(check()).toEqual({ found: true, ok: false, detail: 'its line takes no room' });
	});

	it('only looks at the tab it is given', () => {
		emptyTab('a');
		const other = emptyTab('b');
		other.canvas.append(sized(document.createElement('div'), 5, 5));
		expect(check('a').ok).toBe(true);
		expect(check('b').ok).toBe(false);
	});

	it("hides exactly that tab's line, and nothing else, in the restored pass", () => {
		expect(b16Css('t-1')).toBe('.tab-canvas[data-tab-id="t-1"]>[data-testid="empty-tab"]{display:none !important}');
		const { line, grid } = emptyTab('t-1');
		const style = document.createElement('style');
		style.textContent = b16Css('t-1');
		document.head.append(style);
		try {
			expect(getComputedStyle(line).display).toBe('none');
			expect(getComputedStyle(grid).display).not.toBe('none');
		} finally {
			style.remove();
		}
	});
});
