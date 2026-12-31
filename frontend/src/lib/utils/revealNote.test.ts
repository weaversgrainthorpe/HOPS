import { describe, it, expect, afterEach, vi } from 'vitest';
import { revealNote, closeRevealNotes } from './revealNote';

const pops = () => document.querySelectorAll('[data-reveal-note]');

function mk(text = 'Background image could not be loaded', danger = true) {
  const parent = document.createElement('div');
  const parentClick = vi.fn();
  const parentDbl = vi.fn();
  const parentKey = vi.fn();
  parent.addEventListener('click', parentClick);
  parent.addEventListener('dblclick', parentDbl);
  parent.addEventListener('keydown', parentKey);
  const node = document.createElement('span');
  node.setAttribute('role', 'status');
  node.textContent = text;
  parent.appendChild(node);
  const other = document.createElement('button');
  parent.appendChild(other);
  document.body.appendChild(parent);
  const action = revealNote(node, { text, danger });
  return { parent, node, other, action, parentClick, parentDbl, parentKey };
}

afterEach(() => {
  document.body.innerHTML = '';
});

describe('revealNote: a warning whose full text a press shows (touch has no hover)', () => {
  it('makes the element a button: role, a tab stop, collapsed', () => {
    const { node } = mk();
    expect(node.getAttribute('role')).toBe('button');
    expect(node.tabIndex).toBe(0);
    expect(node.getAttribute('aria-expanded')).toBe('false');
    expect(pops()).toHaveLength(0);
  });

  it('a click (a tap) shows the full text, describes the element by it, and never reaches the folder; a second closes it', () => {
    const { node, parentClick } = mk('Full warning text');
    node.click();
    expect(pops()).toHaveLength(1);
    const pop = pops()[0] as HTMLElement;
    expect(pop.textContent).toBe('Full warning text');
    expect(pop.classList.contains('danger')).toBe(true);
    expect(pop.parentElement).toBe(document.body);
    expect(node.getAttribute('aria-expanded')).toBe('true');
    expect(node.getAttribute('aria-describedby')).toBe(pop.id);
    expect(parentClick).not.toHaveBeenCalled();
    node.click();
    expect(pops()).toHaveLength(0);
    expect(node.getAttribute('aria-expanded')).toBe('false');
    expect(node.hasAttribute('aria-describedby')).toBe(false);
  });

  it('a double click never opens the folder dialog', () => {
    const { node, parentDbl } = mk();
    node.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
    expect(parentDbl).not.toHaveBeenCalled();
  });

  it('Enter and Space toggle it; Escape closes it', () => {
    const { node, parentKey } = mk();
    node.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    expect(pops()).toHaveLength(1);
    expect(parentKey).not.toHaveBeenCalled();
    node.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true }));
    expect(pops()).toHaveLength(0);
    node.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true }));
    expect(pops()).toHaveLength(1);
    node.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    expect(pops()).toHaveLength(0);
  });

  it('a press elsewhere, focus leaving, a scroll or a resize closes it', () => {
    const { node, other } = mk();
    node.click();
    other.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    expect(pops()).toHaveLength(0);
    node.click();
    node.dispatchEvent(new FocusEvent('focusout', { relatedTarget: other }));
    expect(pops()).toHaveLength(0);
    node.click();
    document.dispatchEvent(new Event('scroll'));
    expect(pops()).toHaveLength(0);
    node.click();
    window.dispatchEvent(new Event('resize'));
    expect(pops()).toHaveLength(0);
  });

  it('a press on the element itself does not close it before its click toggles', () => {
    const { node } = mk();
    node.click();
    node.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    expect(pops()).toHaveLength(1);
  });

  it('removed (the warning goes): its popup goes too; switched off: back to its own role, no tab stop, a click passes', () => {
    const a = mk();
    a.node.click();
    a.action.destroy();
    expect(pops()).toHaveLength(0);
    const b = mk();
    b.action.update(null);
    expect(b.node.getAttribute('role')).toBe('status');
    expect(b.node.hasAttribute('tabindex')).toBe(false);
    b.node.click();
    expect(pops()).toHaveLength(0);
    expect(b.parentClick).toHaveBeenCalled();
  });

  it('a warning (not an error) is drawn in the warning colour', () => {
    const { node } = mk('Colour', false);
    node.click();
    expect((pops()[0] as HTMLElement).classList.contains('danger')).toBe(false);
  });

  it('its accessible name is its full text (never the drawn "!" mark); switched off, its own label is back', () => {
    const { node, action } = mk('Full words');
    expect(node.getAttribute('aria-label')).toBe('Full words');
    action.update(null);
    expect(node.hasAttribute('aria-label')).toBe(false);
  });

  it('closeRevealNotes (a drag starting) closes every shown popup', () => {
    const a = mk('One');
    const b = mk('Two');
    a.node.click();
    b.node.click();
    expect(pops()).toHaveLength(2);
    closeRevealNotes();
    expect(pops()).toHaveLength(0);
    expect(a.node.getAttribute('aria-expanded')).toBe('false');
    expect(b.node.getAttribute('aria-expanded')).toBe('false');
    a.node.click();
    expect(pops()).toHaveLength(1);
  });
});

describe('revealNote with a fix (owner K2: a folder too small, in the tightest title bar)', () => {
  function mkFix() {
    const run = vi.fn();
    const node = document.createElement('span');
    document.body.appendChild(node);
    const other = document.createElement('button');
    document.body.appendChild(other);
    revealNote(node, { text: '"Plex" can\'t be shown at its full size.', danger: true, action: { label: 'Make this folder big enough', run } });
    return { node, other, run };
  }
  const fixBtn = () => document.querySelector('[data-reveal-note] button') as HTMLButtonElement | null;

  it('a press shows the words and a normal button; the button runs the fix and closes the popup', () => {
    const { node, run } = mkFix();
    node.click();
    const btn = fixBtn()!;
    expect(btn.textContent).toBe('Make this folder big enough');
    expect(btn.classList.contains('btn-secondary')).toBe(true);
    expect(document.getElementById(node.getAttribute('aria-describedby')!)!.textContent).toBe('"Plex" can\'t be shown at its full size.');
    btn.click();
    expect(run).toHaveBeenCalledTimes(1);
    expect(pops()).toHaveLength(0);
  });

  it('a mouse press on the button in Safari or macOS Firefox (they focus no button, so focus goes nowhere) still runs the fix', () => {
    const { node, other, run } = mkFix();
    node.focus();
    node.click();
    const btn = fixBtn()!;
    btn.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    node.dispatchEvent(new FocusEvent('focusout', { bubbles: true, relatedTarget: null }));
    expect(pops()).toHaveLength(1);
    btn.click();
    expect(run).toHaveBeenCalledTimes(1);
    expect(pops()).toHaveLength(0);
    // The same with focus inside the popup (on its button); a press elsewhere still closes it.
    node.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    fixBtn()!.dispatchEvent(new FocusEvent('focusout', { bubbles: true, relatedTarget: null }));
    expect(pops()).toHaveLength(1);
    other.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    expect(pops()).toHaveLength(0);
  });

  it('from the keyboard: Enter opens it with focus on the fix; Escape closes it and focus goes back', () => {
    const { node } = mkFix();
    node.focus();
    node.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    expect(document.activeElement).toBe(fixBtn());
    document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    expect(pops()).toHaveLength(0);
    expect(document.activeElement).toBe(node);
  });

  it('focus leaving the popup (Tab away) closes it', () => {
    const { node, other } = mkFix();
    node.focus();
    node.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true }));
    fixBtn()!.dispatchEvent(new FocusEvent('focusout', { bubbles: true, relatedTarget: other }));
    expect(pops()).toHaveLength(0);
  });
});
