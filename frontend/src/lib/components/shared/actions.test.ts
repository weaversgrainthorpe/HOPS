import { describe, it, expect } from 'vitest';
import { ACTIONS, actionFor, actionClass } from './actions';

describe('the one set of action buttons', () => {
  it('uses the edit toolbar icons for Undo, Redo, Discard and Save', () => {
    expect(ACTIONS.undo.icon).toBe('mdi:undo');
    expect(ACTIONS.redo.icon).toBe('mdi:redo');
    expect(ACTIONS.discard.icon).toBe('mdi:close-circle-outline');
    expect(ACTIONS.save.icon).toBe('mdi:content-save');
  });

  it('has one plain word per action', () => {
    expect(Object.fromEntries(Object.entries(ACTIONS).map(([k, a]) => [k, a.label]))).toEqual({
      save: 'Save', create: 'Create', add: 'Add', edit: 'Edit…', discard: 'Discard', undo: 'Undo', redo: 'Redo',
      cancel: 'Cancel', delete: 'Delete', duplicate: 'Duplicate', reset: 'Reset to default',
      retry: 'Retry', copy: 'Copy', 'turn-off': 'Turn off', 'turn-on': 'Turn on', dismiss: 'Dismiss', restore: 'Restore', rename: 'Rename…', export: 'Export',
      locate: 'Locate', open: 'Open address', clear: 'Clear'
    });
  });

  it('Edit… has the pencil, Retry the refresh arrows, Add the plus (Task 51)', () => {
    expect(ACTIONS.edit.icon).toBe('mdi:pencil');
    expect(ACTIONS.retry.icon).toBe('mdi:refresh');
    expect(ACTIONS.add.icon).toBe('mdi:plus');
    expect(ACTIONS.copy.icon).toBe('mdi:content-copy');
  });

  it('Dismiss is a small secondary with the close cross (B3)', () => {
    expect(ACTIONS.dismiss).toMatchObject({ icon: 'mdi:close', label: 'Dismiss', style: 'secondary' });
    expect(actionFor('Dismiss')).toBe('dismiss');
    expect(actionFor('Dismiss report')).toBe('dismiss');
  });

  it('Rename… has its own icon, never the pencil (the pencil is Edit… alone; B2)', () => {
    expect(ACTIONS.rename.icon).not.toBe(ACTIONS.edit.icon);
    expect(actionFor('Rename category…')).toBe('rename');
  });

  it('Duplicate has its own icon (the menu\'s), never Copy\'s', () => {
    expect(ACTIONS.duplicate.icon).toBe('mdi:content-duplicate');
    expect(ACTIONS.duplicate.icon).not.toBe('mdi:content-copy');
  });

  it('gives every action an icon', () => {
    for (const a of Object.values(ACTIONS)) expect(a.icon).toMatch(/^mdi:/);
  });

  it('is primary for Save, Create and Add, danger for Delete, secondary for the rest', () => {
    expect(actionClass('save')).toBe('btn-primary');
    expect(actionClass('create')).toBe('btn-primary');
    expect(actionClass('add')).toBe('btn-primary');
    expect(actionClass('delete')).toBe('btn-danger');
    for (const k of ['edit', 'discard', 'undo', 'redo', 'cancel', 'duplicate', 'reset', 'retry', 'copy', 'dismiss'] as const) {
      expect(actionClass(k)).toBe('btn-secondary');
    }
  });

  it('finds the action a button label names, and nothing for any other label', () => {
    expect(actionFor('Delete')).toBe('delete');
    expect(actionFor('Cancel')).toBe('cancel');
    expect(actionFor('Reset to default')).toBe('reset');
    expect(actionFor('Delete anyway')).toBe('delete');
    expect(actionFor('Discard staged restore')).toBe('discard');
    expect(actionFor('Sign out')).toBeNull();
    expect(actionFor('Confirm')).toBeNull();
    expect(actionFor(undefined)).toBeNull();
    expect(actionFor('Saved')).toBeNull();
    expect(actionFor('Edit…')).toBe('edit');
    expect(actionFor('Edit')).toBe('edit');
    expect(actionFor('Retry')).toBe('retry');
  });

  // Clear (3.7c E1, held decision 2 "a"): the latest scan's results go for good, so it has Delete's danger look, with
  // its own icon (the eraser) and busy word.
  it('Clear has the danger look, the eraser and "Clearing…"; a confirm dialog\'s Clear gets it too', () => {
    expect(ACTIONS.clear).toEqual({ icon: 'mdi:eraser', label: 'Clear', style: 'danger', busyLabel: 'Clearing…' });
    expect(actionClass('clear')).toBe('btn-danger');
    expect(ACTIONS.clear.icon).not.toBe(ACTIONS.delete.icon);
    expect(actionFor('Clear')).toBe('clear');
  });
});
