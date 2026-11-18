// What the UI rulebook says each role looks like, as CSS expressions the census resolves in each
// theme (so `var(--text-secondary)` is compared with the measured colour in dark AND light).
//
// SOURCE: the FINAL rulebook, design/ui-rulebook.md (approved by the owner 2026-11-18). When the
// rulebook changes, update this one file from it.
//
// Only properties the rulebook states are listed. A role that isn't here is still measured and
// reported (its distinct looks), it just has nothing to be compared with.

export const RULEBOOK_SOURCE = 'design/ui-rulebook.md (final, approved 2026-11-18)';

export interface RuleExpectation {
  /** The rulebook entry, as it is numbered and named there. */
  entry: string;
  /** property -> CSS expression. Properties: color, background, font-size, font-weight, font-style,
   *  text-decoration, radius, padding, border-color, font, line-height. */
  expect: Record<string, string>;
  /** Overrides at phone width (375px), where the rulebook says the look changes. */
  phone?: Record<string, string>;
}

const FIELD = { background: 'var(--bg-secondary)', 'font-size': 'max(16px, 1rem)', radius: 'var(--radius-md)', 'border-color': 'var(--field-border)' };
const BUTTON = { radius: 'var(--radius-md)', 'text-decoration': 'none' };

export const RULEBOOK: Record<string, RuleExpectation> = {
  // A. Colour and text
  link: { entry: '1. Link', expect: { color: 'var(--accent-text)', 'text-decoration': 'underline' } },
  // Inside problem, warning or information text the colour is the text around it (inherit), so only the
  // underline can be compared.
  'link-in-tone': { entry: '1. Link (inside coloured text: colour inherited)', expect: { 'text-decoration': 'underline' } },
  'link-nav': { entry: '1. Link (navigation menus and the Settings sidebar)', expect: { 'text-decoration': 'none' } },
  'body-text': { entry: '3. Body text', expect: { color: 'var(--text-primary)', 'font-size': '1rem' } },
  hint: { entry: '4. Hint', expect: { color: 'var(--text-secondary)', 'font-size': 'var(--font-small)', 'font-style': 'normal' } },
  problem: { entry: '5. Problem text', expect: { color: 'var(--color-error-text)', 'font-size': 'var(--font-small)' } },
  warning: { entry: '6. Warning text', expect: { color: 'var(--color-warning-text)' } },
  success: { entry: '8. Success text', expect: { color: 'var(--color-success-text)' } },
  code: { entry: '9. Code and exact text', expect: { font: 'var(--font-mono)' } },
  // B. Page structure
  'page-title': { entry: '10. Page title', expect: { 'font-size': 'var(--font-h2)', color: 'var(--accent-text)' } },
  lede: { entry: '12. Lede', expect: { color: 'var(--text-secondary)' } },
  'sub-title': { entry: '13. Sub-heading', expect: { 'font-size': 'var(--font-h3)', color: 'var(--text-primary)' } },
  // C. Buttons
  'button-primary': { entry: '15. Button kinds / 61. corners', expect: BUTTON },
  'button-secondary': { entry: '15. Button kinds / 61. corners', expect: BUTTON },
  'button-danger': { entry: '15. Button kinds / 61. corners', expect: BUTTON },
  'button-warning': { entry: '15. Button kinds / 61. corners', expect: BUTTON },
  'button-other': { entry: '1. Link ("a <button> never looks like a link")', expect: { 'text-decoration': 'none' } },
  // D. Form controls
  label: { entry: '19. Field layout (labels bold at 1rem)', expect: { color: 'var(--text-primary)', 'font-size': '1rem', 'font-weight': '600' } },
  'label-choice': { entry: '19. Field layout (a choice label beside a tick box or radio)', expect: { 'font-size': '1rem', 'font-weight': '400' } },
  'field-text': { entry: '20. Text field', expect: { ...FIELD, padding: '0.5rem' } },
  'field-search': { entry: '20. Text field / 28. Search box', expect: FIELD },
  'field-select': { entry: '22. Drop-down (the global field look)', expect: FIELD },
  // E. Dialogs, pop-ups and messages
  dialog: { entry: '29. Dialog', expect: { background: 'var(--bg-secondary)', radius: '0.75rem' }, phone: { radius: '0px' } },
  'hover-card': { entry: '33. Hover card', expect: { background: 'var(--bg-secondary)', radius: '0.5rem' } },
  toast: { entry: '34. Toast', expect: { color: 'var(--on-status-solid)', 'font-size': 'var(--font-small)' } },
  'warning-pop': { entry: '35. Warning pop-up', expect: { color: 'var(--on-status-solid)', 'font-size': 'var(--font-tiny)', 'font-weight': '600' } },
  menu: { entry: '36. Menu', expect: { background: 'var(--bg-secondary)' } },
  'empty-state': { entry: '40. Empty and no-match', expect: { color: 'var(--text-secondary)' } },
  // F. Lists
  badge: { entry: '49. Badges / 61. small text', expect: { 'font-size': 'var(--font-tiny)' } }
};
