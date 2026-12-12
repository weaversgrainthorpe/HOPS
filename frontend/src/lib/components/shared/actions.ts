/**
 * The one set of action buttons (Save, Discard, Undo, Redo, Cancel, Delete…): the same icon, word
 * and button class wherever the action appears. There is no Close: every dialog closes with its ×
 * (CloseButton), an in-page panel with PanelClose. The icons are the dashboard edit toolbar's.
 * ActionButton draws a button from this; the edit toolbar and the confirm dialog read it too.
 */
export type ActionKind =
  | 'save' | 'create' | 'add' | 'edit' | 'discard' | 'undo' | 'redo' | 'cancel' | 'delete' | 'duplicate'
  | 'reset' | 'retry' | 'copy' | 'turn-off' | 'turn-on' | 'dismiss' | 'restore' | 'rename' | 'export'
  | 'locate' | 'open' | 'clear';

export interface ActionLook {
  icon: string;
  label: string;
  /** Primary for Save, Create and Add, danger for Delete and Clear, secondary for the rest. */
  style: 'primary' | 'secondary' | 'danger';
  /** Shown while the action runs. */
  busyLabel?: string;
}

export const ACTIONS: Record<ActionKind, ActionLook> = {
  save: { icon: 'mdi:content-save', label: 'Save', style: 'primary', busyLabel: 'Saving…' },
  create: { icon: 'mdi:plus', label: 'Create', style: 'primary', busyLabel: 'Creating…' },
  /** Puts something that already exists into a list (an icon, a category, found tiles), where Create makes it new. */
  add: { icon: 'mdi:plus', label: 'Add', style: 'primary', busyLabel: 'Adding…' },
  /** Opens a dialog to change it, hence the dots. */
  edit: { icon: 'mdi:pencil', label: 'Edit…', style: 'secondary' },
  discard: { icon: 'mdi:close-circle-outline', label: 'Discard', style: 'secondary' },
  undo: { icon: 'mdi:undo', label: 'Undo', style: 'secondary' },
  redo: { icon: 'mdi:redo', label: 'Redo', style: 'secondary' },
  cancel: { icon: 'mdi:close', label: 'Cancel', style: 'secondary', busyLabel: 'Cancelling…' },
  delete: { icon: 'mdi:trash-can', label: 'Delete', style: 'danger', busyLabel: 'Deleting…' },
  duplicate: { icon: 'mdi:content-duplicate', label: 'Duplicate', style: 'secondary' },
  reset: { icon: 'mdi:restart', label: 'Reset to default', style: 'secondary' },
  /** Something didn't load or didn't work: do it again. Never "Try again" or "Reload". */
  retry: { icon: 'mdi:refresh', label: 'Retry', style: 'secondary', busyLabel: 'Retrying…' },
  copy: { icon: 'mdi:content-copy', label: 'Copy', style: 'secondary' },
  /** Switches a detector off or on (a badge beside it reads "Off"). Never Disable / Enable / Switch. */
  'turn-off': { icon: 'mdi:toggle-switch-off-outline', label: 'Turn off', style: 'secondary' },
  'turn-on': { icon: 'mdi:toggle-switch-outline', label: 'Turn on', style: 'secondary' },
  /** Takes a notice or a report off the page (it changes nothing else). Drawn small (ActionButton `small`). */
  dismiss: { icon: 'mdi:close', label: 'Dismiss', style: 'secondary' },
  /** Puts a backup back (Backups' rows). */
  restore: { icon: 'mdi:restore', label: 'Restore', style: 'secondary', busyLabel: 'Restoring…' },
  /** Opens a form to change a name only. Its own icon: the pencil means Edit… alone. */
  rename: { icon: 'mdi:form-textbox', label: 'Rename…', style: 'secondary' },
  /** Saves dashboards to a file (the icon vocabulary's Export). */
  export: { icon: 'mdi:export', label: 'Export', style: 'secondary', busyLabel: 'Exporting…' },
  /** Shows where a tile or picture is: its dashboard, tab and folder, with the tile marked (showOnDashboard). */
  locate: { icon: 'mdi:crosshairs-gps', label: 'Locate', style: 'secondary' },
  /** Opens a tile's address in a new browser tab ("Open …" for other destinations). */
  open: { icon: 'mdi:open-in-new', label: 'Open address', style: 'secondary' },
  /** Empties Discovery's latest scan or file check (Settings › Discovery, 3.7c E1): its results go for good, hence
   *  Delete's danger look; its own icon, the eraser (the broom is Backups' Clean up now). */
  clear: { icon: 'mdi:eraser', label: 'Clear', style: 'danger', busyLabel: 'Clearing…' }
};

/** The shared button class for an action (app.css). */
export function actionClass(kind: ActionKind): string {
  return `btn-${ACTIONS[kind].style}`;
}

/** A label's first word without its dots ("Edit…" is Edit). */
function firstWord(label: string): string {
  return label.trim().split(/\s+/)[0].replace(/…$/, '');
}

const BY_FIRST_WORD = new Map<string, ActionKind>(
  (Object.keys(ACTIONS) as ActionKind[]).map((k) => [firstWord(ACTIONS[k].label), k])
);

/**
 * The action a button label names by its first word ("Delete anyway" is Delete), or null when it
 * names none of them: a label passed in from elsewhere (a confirm dialog) still gets the right icon.
 */
export function actionFor(label: string | undefined | null): ActionKind | null {
  if (!label) return null;
  return BY_FIRST_WORD.get(firstWord(label)) ?? null;
}
