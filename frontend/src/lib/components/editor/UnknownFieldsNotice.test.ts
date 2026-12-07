import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getUnknownFields: vi.fn(),
  removeUnknownFields: vi.fn()
}));
vi.mock('$lib/stores/config', async () => ({
  ...(await vi.importActual<object>('$lib/stores/config')),
  loadConfig: vi.fn(() => Promise.resolve())
}));

import * as api from '$lib/utils/api';
import { loadConfig } from '$lib/stores/config';
import UnknownFieldsNotice from './UnknownFieldsNotice.svelte';
import { apply } from '$lib/stores/editSession';
import { updateNode } from '$lib/editor/treeOps';
import { setLayout, resetEditor, startSession } from './editorTestKit';
import type { TreeItem } from '$lib/types/layout';

const get = vi.mocked(api.getUnknownFields);
const remove = vi.mocked(api.removeUnknownFields);
const props = { dashboardId: 'd1', revision: 5 };

beforeEach(() => {
  vi.clearAllMocks();
  resetEditor();
  setLayout();
  startSession();
  try { sessionStorage.clear(); } catch { /* ignore */ }
  get.mockResolvedValue([]);
  remove.mockResolvedValue({ removed: 1, revision: 6 });
});
afterEach(() => vi.restoreAllMocks());

describe('UnknownFieldsNotice', () => {
  it('is hidden when there are none', async () => {
    const { container } = render(UnknownFieldsNotice, props);
    await waitFor(() => expect(get).toHaveBeenCalledWith('d1'));
    await tick();
    expect(container.textContent?.trim()).toBe('');
  });

  it('lists them', async () => {
    get.mockResolvedValue(['"mystery" (tab "Home", tile "Plex")', '"foo" (the dashboard)']);
    render(UnknownFieldsNotice, props);
    expect(await screen.findByText(/This dashboard has 2 settings HOPS doesn't recognise \(kept from an older import\)\./)).toBeInTheDocument();
    expect(screen.getByText('"mystery" (tab "Home", tile "Plex")')).toBeInTheDocument();
    expect(screen.getByText('"foo" (the dashboard)')).toBeInTheDocument();
  });

  it('Remove calls the API, reloads the config and hides the notice', async () => {
    get.mockResolvedValueOnce(['foo']).mockResolvedValue([]);
    render(UnknownFieldsNotice, props);
    await fireEvent.click(await screen.findByRole('button', { name: 'Remove them' }));
    await waitFor(() => expect(remove).toHaveBeenCalledWith('d1', 5));
    await waitFor(() => expect(loadConfig).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByText(/doesn't recognise/)).toBeNull());
  });

  it('Remove asks again and shows what is still there, with a reason', async () => {
    get.mockResolvedValueOnce(['foo', 'bar']).mockResolvedValueOnce(['bar']);
    remove.mockResolvedValue({ removed: 1, revision: 6 });
    render(UnknownFieldsNotice, props);
    await fireEvent.click(await screen.findByRole('button', { name: 'Remove them' }));
    expect(await screen.findByText(/This dashboard has 1 setting HOPS doesn't recognise/)).toBeInTheDocument();
    expect(screen.getByText('bar')).toBeInTheDocument();
    expect(screen.getByText(/still there after the removal/)).toBeInTheDocument();
  });

  it('Remove with nothing removed writes nothing: no config reload, no expected save', async () => {
    get.mockResolvedValueOnce(['foo']).mockResolvedValueOnce([]);
    remove.mockResolvedValue({ removed: 0, revision: 5 });
    const spy = vi.spyOn(await import('$lib/stores/editSession'), 'expectExternalSave');
    render(UnknownFieldsNotice, props);
    await fireEvent.click(await screen.findByRole('button', { name: 'Remove them' }));
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.queryByText(/doesn't recognise/)).toBeNull());
    expect(loadConfig).not.toHaveBeenCalled();
    expect(spy).not.toHaveBeenCalled();
  });

  it('a failed removal keeps the notice and shows the reason', async () => {
    get.mockResolvedValue(['foo']);
    remove.mockRejectedValue(new Error('Dashboard changed elsewhere'));
    render(UnknownFieldsNotice, props);
    await fireEvent.click(await screen.findByRole('button', { name: 'Remove them' }));
    expect(await screen.findByText(/Couldn't remove them: Dashboard changed elsewhere/)).toBeInTheDocument();
    expect(screen.getByText(/doesn't recognise/)).toBeInTheDocument();
    expect(loadConfig).not.toHaveBeenCalled();
  });

  it('a failed fetch says so, with Retry, and Retry asks again', async () => {
    get.mockRejectedValueOnce(new Error('HTTP 500'));
    get.mockResolvedValueOnce(['foo']);
    render(UnknownFieldsNotice, props);
    expect(await screen.findByText(/Couldn't check for unrecognised settings \(HTTP 500\)/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByText(/doesn't recognise/)).toBeInTheDocument();
  });

  it('Dismiss hides it and is remembered for that dashboard and revision', async () => {
    get.mockResolvedValue(['foo']);
    const first = render(UnknownFieldsNotice, props);
    await fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByText(/doesn't recognise/)).toBeNull();
    first.unmount();
    const again = render(UnknownFieldsNotice, props);
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    await tick();
    expect(again.container.textContent?.trim()).toBe('');
    again.unmount();
    render(UnknownFieldsNotice, { ...props, revision: 6 });
    expect(await screen.findByText(/doesn't recognise/)).toBeInTheDocument();
  });

  it('sessionStorage throwing does not break it', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked'); });
    get.mockResolvedValue(['foo']);
    render(UnknownFieldsNotice, props);
    await fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByText(/doesn't recognise/)).toBeNull();
  });

  it('Remove is held back while there are unsaved edits, and says why', async () => {
    get.mockResolvedValue(['foo']);
    apply('Rename', (d) => updateNode(d, 'a', { name: 'Changed' } as Partial<TreeItem>));
    render(UnknownFieldsNotice, props);
    const btn = await screen.findByRole('button', { name: 'Remove them' });
    expect((btn as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/Save or discard your changes first/)).toBeInTheDocument();
  });

  it('says how many in one line and lists them under Show which', async () => {
    get.mockResolvedValue(['tile "A" › foo', 'tile "B" › bar']);
    render(UnknownFieldsNotice, props);
    expect(await screen.findByText(/has 2 settings HOPS doesn't recognise \(kept from an older import\)\.$/)).toBeInTheDocument();
    expect(screen.getByText('Show which')).toBeInTheDocument();
    expect(screen.getByText('tile "A" › foo')).toBeInTheDocument();
    expect(screen.getByText('tile "B" › bar')).toBeInTheDocument();
  });
});
