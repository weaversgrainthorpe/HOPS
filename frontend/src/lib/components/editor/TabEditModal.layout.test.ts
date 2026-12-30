import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, within, cleanup } from '@testing-library/svelte';
import TabEditModal from '../admin/TabEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';

beforeEach(() => editMode.set(true));
afterEach(() => editMode.set(false));

describe('TabEditModal has no layout (every tab is a grid)', () => {
  it('offers no Layout or Design width, and Save passes no layout', async () => {
    const onSave = vi.fn();
    render(TabEditModal, { tabName: 'Media', onSave, onCancel: vi.fn() });
    expect(screen.queryByLabelText('Layout')).toBeNull();
    expect(screen.queryByLabelText(/Design width/)).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(onSave.mock.calls[0][0]).toBe('Media');
    // name, icon (its pointer), iconBgColor, color, opacity, background, status checks, text colour, text opacity, icon opacity
    expect(onSave.mock.calls[0]).toHaveLength(10);
    expect(onSave.mock.calls[0][7]).toBeUndefined(); // Auto: the key is removed
  });
});

// A tab draws an icon only with one chosen, so with none it keeps no icon look: Save sends neither (Task 5.A3c; the
// server would drop them and say so). With an icon they are kept.
describe('TabEditModal icon look', () => {
  it('with no icon, Save sends no icon background or icon opacity; with an icon it keeps them', async () => {
    const onSave = vi.fn();
    render(TabEditModal, { tabName: 'Media', tabIconBgColor: '#112233', tabIconOpacity: 0.5, onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave.mock.calls[0][1]).toBeUndefined(); // no icon
    expect(onSave.mock.calls[0][2]).toBeUndefined(); // icon background
    expect(onSave.mock.calls[0][9]).toBeUndefined(); // icon opacity
    cleanup();
    const kept = vi.fn();
    render(TabEditModal, { tabName: 'Media', tabIcon: 'mdi:home', tabIconBgColor: '#112233', tabIconOpacity: 0.5, onSave: kept, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(kept.mock.calls[0][2]).toBe('#112233');
    expect(kept.mock.calls[0][9]).toBe(0.5);
  });
});

describe('TabEditModal background', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify({ categories: [], images: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    ));
  });
  afterEach(() => vi.unstubAllGlobals());

  it('always offers the background picker (no per-tab switch any more)', () => {
    render(TabEditModal, { tabName: 'Media', onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByRole('button', { name: 'Background…' })).toBeInTheDocument();
    expect(screen.queryByText(/Individual backgrounds per tab/)).toBeNull();
  });
  it('says it uses the dashboard background when it has none of its own (no inherit form: nothing kept)', () => {
    render(TabEditModal, { tabName: 'Media', onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByText(/dashboard background/i, { selector: '.background-status' }).textContent).not.toMatch(/kept/i);
  });
  it('a picked background is staged and passed with the dialog Save; Cancel passes nothing', async () => {
    const onSave = vi.fn();
    const onCancel = vi.fn();
    render(TabEditModal, { tabName: 'Media', onSave, onCancel });
    await fireEvent.click(screen.getByRole('button', { name: 'Background…' }));
    await fireEvent.click(screen.getByRole('radio', { name: 'Its own background' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Colour$/ }));
    await fireEvent.click(within(screen.getByRole('dialog', { name: /background$/i })).getByRole('button', { name: 'Save' }));
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByText(/applies when you save/i, { selector: '.background-status' })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
    expect(onSave.mock.calls[0][5]).toMatchObject({ kind: 'colour' });
  });
  it('without a pick, Save passes no background change; None passes null', async () => {
    const onSave = vi.fn();
    const { unmount } = render(TabEditModal, { tabName: 'Media', tabBackground: { kind: 'colour', color: '#000000' }, onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
    expect(onSave.mock.calls[0][5]).toBeUndefined();
    unmount();
    const onSave2 = vi.fn();
    render(TabEditModal, { tabName: 'Media', tabBackground: { kind: 'colour', color: '#000000' }, onSave: onSave2, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Background…' }));
    await fireEvent.click(screen.getByRole('button', { name: /^None$/ }));
    await fireEvent.click(within(screen.getByRole('dialog', { name: /background$/i })).getByRole('button', { name: 'Save' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
    expect(onSave2.mock.calls[0][5]).toBeNull();
  });
});

// Fix round 1: a tab has the same Text colour control as tiles and folders (the one rule).
describe('TabEditModal text colour', () => {
  it('a stored Light shows checked and is saved; Auto saves as undefined', async () => {
    const onSave = vi.fn();
    render(TabEditModal, { tabName: 'Media', tabColor: '#0f172a', tabTextColor: 'light', onSave, onCancel: vi.fn() });
    expect(screen.getByRole('radio', { name: 'Light' })).toBeChecked();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave.mock.calls[0][7]).toBe('light');
  });
  it('an explicit choice that is hard to read is warned about, as on tiles and folders', async () => {
    render(TabEditModal, { tabName: 'Media', tabColor: '#f59e0b', onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.queryByText(/hard to read/i)).toBeNull();
    await fireEvent.click(screen.getByRole('radio', { name: 'Light' }));
    expect(screen.getByText(/hard to read/i).closest('[data-contrast-warning]')).toBeTruthy();
  });
  it('no colour: says the choice applies when the tab has a colour', () => {
    render(TabEditModal, { tabName: 'Media', onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByText('Text colour applies when the tab has a colour.')).toBeTruthy();
  });
});

describe('TabEditModal unreadable colour (fix round 2)', () => {
  it('a stored colour that cannot be read is named in the dialog; a picked colour clears it', async () => {
    render(TabEditModal, { tabName: 'Media', tabColor: 'bluish', onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.getByText("Its colour can't be read, so the theme colour shows. Pick a colour above.")).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Blue' }));
    expect(screen.queryByText(/can't be read/)).toBeNull();
  });
});

describe('TabEditModal Duplicate (audit #6)', () => {
  it('Duplicate waits while the dialog has unsaved changes, and says why (as tiles and folders)', async () => {
    const onDuplicate = vi.fn();
    render(TabEditModal, { tabName: 'Media', onSave: vi.fn(), onCancel: vi.fn(), onDuplicate });
    const dup = screen.getByRole('button', { name: /Duplicate/ }) as HTMLButtonElement;
    expect(dup.disabled).toBe(false);
    expect(screen.queryByText('Save your changes before duplicating.')).toBeNull();
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Movies' } });
    expect(dup.disabled).toBe(true);
    expect(screen.getByText('Save your changes before duplicating.')).toBeTruthy();
    expect(dup.getAttribute('aria-describedby')).toBe('tab-dup-hint');
    await fireEvent.click(dup);
    expect(onDuplicate).not.toHaveBeenCalled();
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Media' } });
    expect(dup.disabled).toBe(false);
    await fireEvent.click(screen.getByRole('radio', { name: 'Light' }));
    expect(dup.disabled).toBe(true);
  });
});

describe('TabEditModal Move or copy to… (A24-2)', () => {
  it('waits while the dialog has unsaved changes, and says why, as Duplicate does', async () => {
    const onMoveCopy = vi.fn();
    render(TabEditModal, { tabName: 'Media', onSave: vi.fn(), onCancel: vi.fn(), onMoveCopy });
    const move = screen.getByRole('button', { name: /Move or copy to/ }) as HTMLButtonElement;
    expect(move.disabled).toBe(false);
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Movies' } });
    move.click(); // as a person's click: a held button ignores it
    expect(onMoveCopy).not.toHaveBeenCalled();
    expect(move.disabled).toBe(true);
    expect(screen.getByText('Save your changes before moving or copying.').id).toBe(move.getAttribute('aria-describedby'));
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Media' } });
    await fireEvent.click(move);
    expect(onMoveCopy).toHaveBeenCalledTimes(1);
  });
});

// Decision 5 (phase 3.2b step 14): Reset sets a look value absent and shows "Default"; the save passes it absent.
describe('the tab dialog: Reset shows Default and saves the key absent', () => {
  it('icon opacity and background opacity', async () => {
    const onSave = vi.fn();
    render(TabEditModal, { tabName: 'Media', tabIcon: 'mdi:movie', tabColor: '#334455', tabOpacity: 0.5, tabIconOpacity: 0.6, onSave, onCancel: vi.fn() });
    for (const name of ['icon opacity', 'background opacity']) {
      await fireEvent.click(screen.getByRole('button', { name: `Reset to default: ${name}` }));
      expect(screen.getByRole('button', { name: `Reset to default: ${name}` }).closest('[data-range-field]')!.textContent).toContain('Default');
    }
    await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
    const args = onSave.mock.calls[0];
    expect(args[4]).toBeUndefined(); // opacity
    expect(args[9]).toBeUndefined(); // icon opacity
  });
});
