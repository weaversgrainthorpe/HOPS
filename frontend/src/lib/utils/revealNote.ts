// A warning whose full text is reachable without hover (touch has none): `use:revealNote={{ text }}` makes
// the element a button (role, tab stop, aria-expanded) that, on a click or tap, Enter or Space, shows its
// full text in a small popup below it (above when there is no room), and hides it again on a second press,
// Escape, a press elsewhere, focus leaving, scroll or resize. While shown, the element is described by it
// (aria-describedby). Used by an open folder's title-bar warnings in edit mode, which shrink (to a bare "!"
// at the least) when the bar is narrow. The popup sits in document.body (position: fixed), so no folder
// clips it; it appears and goes at once (no animation, whatever the Animations setting or reduced motion).
// Its click, double-click and keys stop at the element, so a press never also selects the folder or opens
// its dialog; its pointerdown is left alone, so a press on it still drags the folder.
import { placeCard } from './hoverCard';

export interface RevealNoteOptions {
  /** The full text shown. */
  text: string;
  /** Drawn as an error (the danger colour) rather than a warning. */
  danger?: boolean;
}

let seq = 0;
/** The popups shown now (each one's close). */
const shown = new Set<() => void>();

/** Close every shown popup: an editor drag starting (dragController.beginDragging) — a popup must never float
 *  where its folder was, over the drag ghost or the dropped layout. */
export function closeRevealNotes(): void {
  for (const close of [...shown]) close();
}

export function revealNote(node: HTMLElement, opts: RevealNoteOptions | null) {
  let current = opts;
  let pop: HTMLElement | null = null;
  const id = `reveal-note-${++seq}`;
  const was = { role: node.getAttribute('role'), tabindex: node.getAttribute('tabindex'), label: node.getAttribute('aria-label') };
  const restore = (name: string, v: string | null) => (v === null ? node.removeAttribute(name) : node.setAttribute(name, v));

  const setup = () => {
    if (current) {
      node.setAttribute('role', 'button');
      node.tabIndex = 0;
      node.setAttribute('aria-expanded', pop ? 'true' : 'false');
      // Its name is its full words: never a drawn mark (a "!" ::before) or the ellipsed text.
      node.setAttribute('aria-label', current.text);
    } else {
      node.removeAttribute('aria-expanded');
      restore('aria-label', was.label);
      restore('role', was.role);
      restore('tabindex', was.tabindex);
    }
  };

  const place = () => {
    if (!pop) return;
    const r = pop.getBoundingClientRect();
    const p = placeCard(
      node.getBoundingClientRect(),
      { width: r.width, height: r.height },
      { width: document.documentElement.clientWidth || window.innerWidth, height: window.innerHeight },
      4
    );
    pop.style.left = `${p.left}px`;
    pop.style.top = `${p.top}px`;
    pop.style.visibility = 'visible';
    pop.dataset.side = p.side;
  };

  const onDocPointer = (e: Event) => {
    const t = e.target as Node | null;
    if (t && (node.contains(t) || pop?.contains(t))) return;
    close();
  };
  const onDocKey = (e: KeyboardEvent) => {
    if (e.key !== 'Escape' || !pop) return;
    e.stopPropagation();
    e.preventDefault();
    close();
  };
  const onAway = () => close();

  function open() {
    if (pop || !current) return;
    pop = document.createElement('div');
    pop.id = id;
    pop.className = `reveal-note-pop${current.danger ? ' danger' : ''}`;
    pop.dataset.revealNote = '';
    pop.textContent = current.text;
    pop.style.visibility = 'hidden';
    document.body.appendChild(pop);
    node.setAttribute('aria-expanded', 'true');
    node.setAttribute('aria-describedby', id);
    place();
    shown.add(close);
    document.addEventListener('pointerdown', onDocPointer, true);
    document.addEventListener('keydown', onDocKey, true);
    document.addEventListener('scroll', onAway, true);
    window.addEventListener('resize', onAway);
  }

  function close() {
    if (!pop) return;
    pop.remove();
    pop = null;
    shown.delete(close);
    if (current) node.setAttribute('aria-expanded', 'false');
    if (node.getAttribute('aria-describedby') === id) node.removeAttribute('aria-describedby');
    document.removeEventListener('pointerdown', onDocPointer, true);
    document.removeEventListener('keydown', onDocKey, true);
    document.removeEventListener('scroll', onAway, true);
    window.removeEventListener('resize', onAway);
  }

  const toggle = () => (pop ? close() : open());

  const onClick = (e: MouseEvent) => {
    if (!current) return;
    e.stopPropagation();
    toggle();
  };
  const onDbl = (e: MouseEvent) => {
    if (current) e.stopPropagation();
  };
  const onKey = (e: KeyboardEvent) => {
    if (!current) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      e.stopPropagation();
      toggle();
    }
  };
  const onFocusOut = (e: FocusEvent) => {
    const to = e.relatedTarget;
    if (to instanceof Node && (node.contains(to) || pop?.contains(to))) return;
    close();
  };

  setup();
  node.addEventListener('click', onClick);
  node.addEventListener('dblclick', onDbl);
  node.addEventListener('keydown', onKey);
  node.addEventListener('focusout', onFocusOut);

  return {
    update(next: RevealNoteOptions | null) {
      current = next;
      if (!current) close();
      else if (pop) {
        pop.textContent = current.text;
        pop.classList.toggle('danger', !!current.danger);
        place();
      }
      setup();
    },
    destroy() {
      close();
      node.removeEventListener('click', onClick);
      node.removeEventListener('dblclick', onDbl);
      node.removeEventListener('keydown', onKey);
      node.removeEventListener('focusout', onFocusOut);
    }
  };
}
