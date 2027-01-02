/**
 * Focus trap utility for modals and dialogs
 * Ensures keyboard focus stays within the modal when open
 * @module focusTrap
 */

/** CSS selectors for focusable elements */
const FOCUSABLE_SELECTORS = [
  'button:not([disabled])',
  'input:not([disabled])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  'a[href]',
  'iframe',
  '[tabindex]:not([tabindex="-1"])'
].join(', ');

/** Options for a focus trap. */
export interface FocusTrapOptions {
  /** Selector (inside the container) of the element to focus first; default: the first focusable one. */
  initialFocus?: string;
  /**
   * With no initialFocus: the part of the container (a selector) whose first field is focused, when it has one
   * (firstField); it has none, the first focusable element as before.
   */
  fieldsIn?: string;
}

/** What a form asks for: a box to type in, a list, a tick or radio, or a choice drawn as buttons (radio, pressed). */
const FIELD_SELECTORS = [
  'input:not([disabled]):not([readonly]):not([type="hidden"]):not([type="file"])',
  'select:not([disabled])',
  'textarea:not([disabled]):not([readonly])',
  '[role="radio"]:not([disabled])',
  'button[aria-pressed]:not([disabled])',
  '[role="treeitem"][tabindex="0"]'
].join(', ');

const shown = (el: HTMLElement): boolean =>
  !el.closest('[hidden], [inert]') && (typeof el.checkVisibility !== 'function' || el.checkVisibility());

/** The first field on show inside `root`; for a group of radio choices, the chosen one (where Tab would go). */
export function firstField(root: ParentNode | null): HTMLElement | null {
  const fields = [...(root?.querySelectorAll<HTMLElement>(FIELD_SELECTORS) ?? [])].filter(shown);
  const first = fields[0];
  if (!first) return null;
  if (first instanceof HTMLInputElement && first.type === 'radio') {
    return fields.find((f) => f instanceof HTMLInputElement && f.type === 'radio' && f.name === first.name && f.checked) ?? first;
  }
  if (first.getAttribute('role') === 'radio') {
    const group = first.closest('[role="radiogroup"]');
    return fields.find((f) => f.getAttribute('aria-checked') === 'true' && f.closest('[role="radiogroup"]') === group) ?? first;
  }
  return first;
}

/**
 * Focus trap controller interface
 */
export interface FocusTrapController {
  /** Activates the focus trap */
  activate: () => void;
  /** Deactivates the focus trap and restores previous focus */
  deactivate: () => void;
}

/**
 * Creates a focus trap for a container element.
 * The trap keeps keyboard focus within the container when using Tab/Shift+Tab.
 *
 * @param container - The HTML element to trap focus within
 * @returns A controller object with activate and deactivate methods
 *
 * @example
 * ```ts
 * const trap = createFocusTrap(modalElement);
 * trap.activate(); // Start trapping focus
 * // ... later
 * trap.deactivate(); // Stop trapping and restore previous focus
 * ```
 */
export function createFocusTrap(container: HTMLElement, options: FocusTrapOptions = {}): FocusTrapController {
  let previouslyFocused: HTMLElement | null = null;

  function getFocusableElements(): HTMLElement[] {
    return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTORS)).filter((el) => !el.hasAttribute('data-trap-end'));
  }

  /**
   * A page shown inside (an iframe) keeps its own keys, so Tab from its last control can't be seen here: the browser moves
   * on to what comes after it. The dialog puts an empty `data-trap-end` element there, and focus that reaches it goes round.
   */
  function handleFocusin(event: FocusEvent) {
    if (event.target instanceof HTMLElement && event.target.hasAttribute('data-trap-end')) getFocusableElements()[0]?.focus();
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.key !== 'Tab') return;

    const focusableElements = getFocusableElements();
    if (focusableElements.length === 0) return;

    const firstElement = focusableElements[0];
    const lastElement = focusableElements[focusableElements.length - 1];

    if (event.shiftKey) {
      // Shift + Tab: going backwards
      if (document.activeElement === firstElement || document.activeElement === container) {
        event.preventDefault();
        lastElement.focus();
      }
    } else {
      // Tab: going forwards
      if (document.activeElement === lastElement || document.activeElement === container) {
        event.preventDefault();
        firstElement.focus();
      }
    }
  }

  function activate() {
    // Store the currently focused element to restore later
    previouslyFocused = document.activeElement as HTMLElement;

    // Add the keydown listener
    container.addEventListener('keydown', handleKeydown);
    container.addEventListener('focusin', handleFocusin);

    // Focus the first focusable element or the container itself
    const focusableElements = getFocusableElements();
    if (focusableElements.length > 0) {
      // Delay focus slightly to allow modal animation to complete
      requestAnimationFrame(() => {
        // The user (or a fast typist) already moved into a field of this dialog: never pull
        // the focus — and what they type next — back to the first one.
        const active = document.activeElement;
        if (active && active !== container && container.contains(active)) return;
        const preferred = options.initialFocus
          ? container.querySelector<HTMLElement>(options.initialFocus)
          : options.fieldsIn
            ? firstField(container.querySelector(options.fieldsIn))
            : null;
        (preferred ?? focusableElements[0]).focus();
      });
    } else {
      // If no focusable elements, make container focusable and focus it
      if (!container.hasAttribute('tabindex')) {
        container.setAttribute('tabindex', '-1');
      }
      container.focus();
    }
  }

  function deactivate() {
    container.removeEventListener('keydown', handleKeydown);
    container.removeEventListener('focusin', handleFocusin);

    // Restore focus to the previously focused element
    if (previouslyFocused && previouslyFocused.focus) {
      previouslyFocused.focus();
    }
  }

  return {
    activate,
    deactivate
  };
}

/**
 * Svelte action for focus trapping.
 * Automatically activates on mount and deactivates on destroy.
 *
 * @param node - The HTML element to apply the focus trap to
 * @returns Svelte action return object with destroy method
 *
 * @example
 * ```svelte
 * <div class="modal" use:focusTrap>
 *   <!-- Modal content -->
 * </div>
 * ```
 */
export function focusTrap(node: HTMLElement, options: FocusTrapOptions = {}): { destroy: () => void } {
  const trap = createFocusTrap(node, options);
  trap.activate();

  return {
    destroy() {
      trap.deactivate();
    }
  };
}
