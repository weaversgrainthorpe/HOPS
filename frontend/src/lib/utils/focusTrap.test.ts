import { describe, it, expect, afterEach } from 'vitest';
import { focusTrap } from './focusTrap';

const frame = () => new Promise((r) => requestAnimationFrame(() => r(null)));

function dialog(): { el: HTMLElement; a: HTMLInputElement; b: HTMLInputElement } {
	const el = document.createElement('div');
	el.innerHTML = '<input id="a" /><input id="b" />';
	document.body.appendChild(el);
	return { el, a: el.querySelector('#a')!, b: el.querySelector('#b')! };
}

afterEach(() => {
	document.body.innerHTML = '';
});

describe('focusTrap initial focus', () => {
	it('focuses the initialFocus element (or the first focusable) one frame after opening', async () => {
		const { el, b } = dialog();
		const t = focusTrap(el, { initialFocus: '#b' });
		await frame();
		expect(document.activeElement).toBe(b);
		t.destroy?.();
	});

	it('never takes the focus back from a field the user already moved into', async () => {
		const { el, a, b } = dialog();
		const t = focusTrap(el, { initialFocus: '#a' });
		b.focus(); // typed into the second field before the frame
		await frame();
		expect(document.activeElement).toBe(b);
		expect(document.activeElement).not.toBe(a);
		t.destroy?.();
	});
});

// Task 9.97 (F8): HOPS can't see the keys pressed in a page shown inside a window, so an end marker after it takes the Tab
// that leaves the page.
describe('an end marker after a page shown inside', () => {
  const opened = async () => {
    const el = document.createElement('div');
    el.innerHTML = '<button id="x">×</button><iframe id="f"></iframe><span id="end" tabindex="0" data-trap-end></span>';
    document.body.appendChild(el);
    const t = focusTrap(el);
    await frame();
    return { el, t, at: (id: string) => el.querySelector<HTMLElement>(id)! };
  };
  it('the focus that reaches it goes round to the first control', async () => {
    const { t, at } = await opened();
    at('#end').focus();
    expect(document.activeElement).toBe(at('#x'));
    t.destroy();
  });
  it('it is never a stop of its own: Shift+Tab from the first control goes to the page', async () => {
    const { t, at } = await opened();
    at('#x').focus();
    at('#x').dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, cancelable: true }));
    expect(document.activeElement).toBe(at('#f'));
    t.destroy();
  });
});

describe('fieldsIn: the first field of a part (a dialog\'s body)', () => {
	const opened = async (body: string, initialFocus?: string) => {
		const el = document.createElement('div');
		el.innerHTML = `<div class="head"><button id="x">×</button></div><div class="body">${body}</div><div class="foot"><button id="del">Delete</button></div>`;
		document.body.appendChild(el);
		focusTrap(el, { fieldsIn: '.body', initialFocus });
		await frame();
		return document.activeElement?.id;
	};
	it('a box to type in, a list or a tick, past anything that is not a field', async () => {
		expect(await opened('<a href="/x" id="l">x</a><button id="b">Do</button><input id="i" />')).toBe('i');
		expect(await opened('<select id="s"></select><input id="i" />')).toBe('s');
		expect(await opened('<input type="hidden" id="h" /><input type="file" id="f" /><input id="off" disabled /><input id="ro" readonly /><textarea id="t"></textarea>')).toBe('t');
	});
	it('a hidden part is passed over', async () => {
		expect(await opened('<div hidden><input id="i" /></div><div inert><input id="j" /></div><input id="k" />')).toBe('k');
	});
	it('a group of choices: the chosen one', async () => {
		expect(await opened('<input type="radio" name="a" id="r1" /><input type="radio" name="a" id="r2" checked />')).toBe('r2');
		expect(await opened('<div role="radiogroup"><button role="radio" aria-checked="false" id="c1"></button><button role="radio" aria-checked="true" id="c2"></button></div><input type="checkbox" id="z" />')).toBe('c2');
	});
	it('no field: the first focusable element as before, never the Delete button', async () => {
		expect(await opened('<p>Gone for good.</p><button id="b">Do</button>')).toBe('x');
	});
	it('initialFocus wins', async () => {
		expect(await opened('<input id="i" />', '#del')).toBe('del');
	});
});
