// A warning whose full text is reachable without hover (touch has none): `use:revealNote={{ text }}` makes
// the element a button (role, tab stop, aria-expanded) that, on a click or tap, Enter or Space, shows its
// full text in a small popup below it (above when there is no room), and hides it again on a second press,
// Escape, a press elsewhere, focus leaving, scroll or resize. While shown, the element is described by it
// (aria-describedby). Used by an open folder's title-bar warnings in edit mode, which shrink (to a bare "!"
// at the least) when the bar is narrow. The popup sits in document.body (position: fixed), so no folder
// clips it; it appears and goes at once (no animation, whatever the Animations setting or reduced motion).
// Its click, double-click and keys stop at the element, so a press never also selects the folder or opens
// its dialog; its pointerdown is left alone, so a press on it still drags the folder.
import { NOTE_OPEN_ATTR, hideHoverCard, placeCard, visibleView } from './hoverCard';

export interface RevealNoteOptions {
  /** The full text shown. */
  text: string;
  /** Drawn as an error (the danger colour) rather than a warning. */
  danger?: boolean;
  /**
   * A one-click fix shown under the text as a normal button (a folder's "Make this folder big enough", owner
   * K2): it runs, then the popup closes. Opened from the keyboard, focus goes to it; Escape closes the popup
   * and puts focus back on the element; Tab away from it closes it.
   */
  action?: { label: string; run: () => void };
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
  let describedBy = id;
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
      visibleView(),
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

  /** The popup's words (its own element, which describes the element) and its fix button, if any. */
  function fill() {
    if (!pop || !current) return;
    pop.replaceChildren();
    const words = document.createElement('span');
    words.id = `${id}-text`;
    words.textContent = current.text;
    pop.appendChild(words);
    pop.classList.toggle('has-action', !!current.action);
    const act = current.action;
    if (act) {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'btn-secondary btn-sm reveal-note-action';
      b.textContent = act.label;
      b.addEventListener('click', (e) => {
        e.stopPropagation();
        close();
        act.run();
      });
      b.addEventListener('keydown', (e) => e.stopPropagation());
      pop.appendChild(b);
    }
  }

  /**
   * Focus left the element or the popup. Only a move to a real element outside both closes it: a mouse press gives
   * none in Safari and macOS Firefox (they don't focus a clicked button), and closing then would take the fix button
   * away before its click. A press elsewhere closes it through onDocPointer.
   */
  const onFocusOut = (e: FocusEvent) => {
    const to = e.relatedTarget;
    if (!(to instanceof Node) || node.contains(to) || pop?.contains(to)) return;
    close();
  };

  function open(fromKey = false) {
    if (pop || !current) return;
    hideHoverCard(); // the same words shown for pointing or focus: one pop-up, never two
    node.setAttribute(NOTE_OPEN_ATTR, '');
    pop = document.createElement('div');
    pop.id = id;
    pop.className = `reveal-note-pop${current.danger ? ' danger' : ''}`;
    pop.dataset.revealNote = '';
    fill();
    pop.style.visibility = 'hidden';
    document.body.appendChild(pop);
    node.setAttribute('aria-expanded', 'true');
    // Described by the words: the popup itself, or (with a fix button in it) just its words.
    describedBy = current.action ? `${id}-text` : id;
    node.setAttribute('aria-describedby', describedBy);
    place();
    pop.addEventListener('focusout', onFocusOut);
    if (fromKey) (pop.querySelector('button') as HTMLButtonElement | null)?.focus();
    shown.add(close);
    document.addEventListener('pointerdown', onDocPointer, true);
    document.addEventListener('keydown', onDocKey, true);
    document.addEventListener('scroll', onAway, true);
    window.addEventListener('resize', onAway);
  }

  function close() {
    if (!pop) return;
    const hadFocus = pop.contains(document.activeElement);
    pop.removeEventListener('focusout', onFocusOut);
    pop.remove();
    pop = null;
    node.removeAttribute(NOTE_OPEN_ATTR);
    shown.delete(close);
    if (current) node.setAttribute('aria-expanded', 'false');
    if (node.getAttribute('aria-describedby') === describedBy) node.removeAttribute('aria-describedby');
    // Escape (or a fix that left the element in place) from inside the popup: focus goes back to the element.
    if (hadFocus && node.isConnected) node.focus();
    document.removeEventListener('pointerdown', onDocPointer, true);
    document.removeEventListener('keydown', onDocKey, true);
    document.removeEventListener('scroll', onAway, true);
    window.removeEventListener('resize', onAway);
  }

  const toggle = (fromKey = false) => (pop ? close() : open(fromKey));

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
      toggle(true);
    }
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
        fill();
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
