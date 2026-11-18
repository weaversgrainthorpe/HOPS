// What the UI rulebook says each role looks like, as CSS expressions the census resolves in each
// theme (so `var(--text-secondary)` is compared with the measured colour in dark AND light).
//
// SOURCE: the DRAFT rulebook (.superpowers/sdd/2026-11-12-security-and-polish/ui-rulebook-draft.md,
// Task 78, 2026-11-18), which the owner has not approved yet. When design/ui-rulebook.md is
// approved, update this one file from it: the census itself doesn't change.
//
// Only properties the rulebook states are listed. A role that isn't here is still measured and
// reported (its distinct looks), it just has nothing to be compared with.

export const RULEBOOK_SOURCE = 'ui-rulebook-draft.md (DRAFT, Task 78, 2026-11-18; not yet approved)';

export interface RuleExpectation {
  /** The rulebook entry, as it is numbered and named there. */
  entry: string;
  /** property -> CSS expression. Properties: color, background, font-size, font-weight, font-style,
   *  text-decoration, radius, padding, border-color, font, line-height. */
  expect: Record<string, string>;
  /** Overrides at phone width (375px), where the rulebook says the look changes. */
  phone?: Record<string, string>;
}

export const RULEBOOK: Record<string, RuleExpectation> = {
  link: { entry: '1. Link', expect: { color: 'var(--accent-text)', 'text-decoration': 'underline' } },
  'link-nav': { entry: '1. Link (navigation menus and the Settings sidebar)', expect: { 'text-decoration': 'none' } },
  'body-text': { entry: '3. Body text', expect: { color: 'var(--text-primary)', 'font-size': '1rem' } },
  hint: { entry: '4. Hint', expect: { color: 'var(--text-secondary)', 'font-size': '0.875rem', 'font-style': 'normal' } },
  problem: { entry: '5. Problem text', expect: { color: 'var(--color-error-text)' } },
  warning: { entry: '6. Warning text', expect: { color: 'var(--color-warning-text)' } },
  success: { entry: '8. Success text', expect: { color: 'var(--color-success-text)' } },
  code: { entry: '9. Code and exact text', expect: { font: 'var(--font-mono)' } },
  'page-title': { entry: '10. Page title', expect: { 'font-size': 'var(--font-h2)', color: 'var(--accent-text)' } },
  lede: { entry: '12. Lede', expect: { color: 'var(--text-secondary)' } },
  'sub-title': { entry: '13. Sub-heading', expect: { 'font-size': 'var(--font-h3)', color: 'var(--text-primary)' } },
  'button-primary': { entry: '15. Button kinds / 61. radii', expect: { radius: 'var(--radius-md)', 'text-decoration': 'none' } },
  'button-secondary': { entry: '15. Button kinds / 61. radii', expect: { radius: 'var(--radius-md)', 'text-decoration': 'none' } },
  'button-danger': { entry: '15. Button kinds / 61. radii', expect: { radius: 'var(--radius-md)', 'text-decoration': 'none' } },
  'button-warning': { entry: '15. Button kinds / 61. radii', expect: { radius: 'var(--radius-md)', 'text-decoration': 'none' } },
  'button-other': { entry: '1. Link ("a button is never underlined")', expect: { 'text-decoration': 'none' } },
  'field-text': {
    entry: '20. Text field',
    expect: { background: 'var(--bg-secondary)', 'font-size': 'max(16px, 1rem)', padding: '0.5rem', radius: 'var(--radius-md)', 'border-color': 'var(--field-border)' }
  },
  'field-search': {
    entry: '20. Text field / 28. Search box',
    expect: { background: 'var(--bg-secondary)', 'font-size': 'max(16px, 1rem)', radius: 'var(--radius-md)', 'border-color': 'var(--field-border)' }
  },
  'field-select': {
    entry: '22. Drop-down (the global field look)',
    expect: { background: 'var(--bg-secondary)', 'font-size': 'max(16px, 1rem)', radius: 'var(--radius-md)', 'border-color': 'var(--field-border)' }
  },
  dialog: { entry: '29. Dialog', expect: { background: 'var(--bg-secondary)', radius: '0.75rem' }, phone: { radius: '0px' } },
  'hover-card': { entry: '33. Hover card', expect: { background: 'var(--bg-secondary)', radius: '0.5rem' } },
  toast: { entry: '34. Toast', expect: { color: 'var(--on-status-solid)' } },
  menu: { entry: '36. Menu', expect: { background: 'var(--bg-secondary)' } },
  'empty-state': { entry: '40. Empty and no-match', expect: { color: 'var(--text-secondary)' } }
};
