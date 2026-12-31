import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';

vi.mock('#lib/utils/api.ts', () => ({
  importConfig: vi.fn(),
  previewImport: vi.fn(),
  httpStatusOf: (e: unknown) => (e as { status?: number })?.status
}));
vi.mock('#lib/stores/toast.ts', () => ({
  toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }
}));

import * as api from '#lib/utils/api.ts';
import { toast } from '#lib/stores/toast.ts';
import ImportModal from './ImportModal.svelte';
import { SIGNED_OUT_TEXT } from '#lib/utils/answerText.ts';
import { importFileDescription } from '#lib/utils/importResult.ts';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const componentFile = './ImportModal.svelte'; // a variable: a literal there becomes a bundled asset's URL

function pickFile() {
  const input = document.querySelector('input[type="file"]') as HTMLInputElement;
  const file = new File(['{}'], 'conf.json', { type: 'application/json' });
  Object.defineProperty(input, 'files', { value: [file] });
  return fireEvent.change(input);
}

const preview = {
  preview: true as const,
  kind: 'A HOPS 3.2.0 export',
  dashboards: [
    { index: 0, name: 'Home', path: '/home', tabs: 2, copyBackgrounds: 0, copyIcons: 0, clash: { id: 'd1', name: 'Home', path: '/home' } },
    { index: 1, name: 'Garage', path: '/garage', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null }
  ]
};

// Choosing a file reads it at once (the dry run): no Next.
async function toChoices() {
  vi.mocked(api.previewImport).mockResolvedValue(preview);
  await pickFile();
  await screen.findByTestId('import-rows');
}

/** An error as the api module throws it for an HTTP answer. */
function httpError(message: string, status: number) {
  return Object.assign(new Error(message), { status });
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.useRealTimers();
});

describe('ImportModal', () => {
  // The counts over 999 in the description are checked on importFileDescription without drawing 1,500 rows
  // (review 3.6c list r3, P13); here a few rows show that the dialog uses it and draws a row's count in the one style.
  it('Auto-match icons says On or Off after its box, and follows it', async () => {
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    const tick = screen.getByRole('checkbox', { name: /^Auto-match icons/ }) as HTMLInputElement;
    const word = () => tick.closest('label')!.textContent!.trim();
    const [was, other] = tick.checked ? ['On', 'Off'] : ['Off', 'On'];
    expect(word()).toBe(was);
    await fireEvent.click(tick);
    expect(word()).toBe(other);
  });

  it('over 999 dashboards and clashes: every count in the description and the rows uses the one number style', async () => {
    const many = Array.from({ length: 1500 }, (_, i) => ({ clash: i < 1200 ? { id: `x${i}` } : null }));
    expect(importFileDescription(many)).toContain('1,500 dashboards in this file. 1,200 have the same name as a dashboard you already have.');
    const dashboards = Array.from({ length: 3 }, (_, i) => ({
      index: i, name: `D${i}`, path: `/d${i}`, tabs: i === 0 ? 1200 : 1, copyBackgrounds: 0, copyIcons: 0, clash: i < 2 ? { id: `x${i}`, name: `D${i}`, path: `/d${i}` } : null
    }));
    vi.mocked(api.previewImport).mockResolvedValue({ ...preview, dashboards });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await pickFile();
    await screen.findByTestId('import-rows');
    const text = [...document.querySelectorAll('p.description')].at(-1)!.textContent!.replace(/\s+/g, ' ');
    expect(text).toBe(importFileDescription(dashboards));
    expect(text).toContain('3 dashboards in this file. 2 have the same name as a dashboard you already have.');
    expect(screen.getAllByTestId('import-row')[0].querySelector('.row-meta')).toHaveTextContent('/d0 · 1,200 tabs');
  });

  it('lists the dashboards, and imports only once every clash has a choice', async () => {
    vi.mocked(api.importConfig).mockResolvedValue({
      success: true,
      message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage"; kept both, the new one is "Home (2)".',
      notCarried: [],
      summary: { added: ['Garage'], replaced: [], renamed: [{ from: 'Home', to: 'Home (2)' }], skipped: [] }
    });
    const onClose = vi.fn();
    const onImportSuccess = vi.fn();
    render(ImportModal, { props: { onClose, onImportSuccess } });
    await toChoices();

    expect(api.importConfig).not.toHaveBeenCalled(); // checking writes nothing
    const rows = screen.getAllByTestId('import-row');
    expect(rows[0]).toHaveTextContent('You already have a dashboard called "Home"');
    expect(rows[1]).toHaveTextContent('Add');
    const go = screen.getByRole('button', { name: /^Import$/ });
    expect(go).toBeDisabled();

    await fireEvent.click(screen.getByRole('radio', { name: /Keep both/ }));
    expect(go).toBeEnabled();
    await fireEvent.click(go);

    const box = await screen.findByTestId('import-success');
    // Review 3.6c list r9, R9-3: the server's sentence is the one place each dashboard is named; no second list.
    expect(box).toHaveTextContent('From a HOPS 3.2.0 export: added 1 dashboard, "Garage"; kept both, the new one is "Home (2)".');
    expect(within(box).queryByTestId('import-summary')).not.toBeInTheDocument();
    expect(box.textContent!.match(/Garage/g)).toHaveLength(1);
    expect(vi.mocked(api.importConfig).mock.calls[0][1]).toMatchObject({ choices: ['keep', 'add'], targets: ['d1', ''], names: ['Home', 'Garage'] });
    expect(onImportSuccess).toHaveBeenCalled();
    await new Promise((r) => setTimeout(r, 1700));
    expect(onClose).not.toHaveBeenCalled(); // the summary stays until closed
  });

  it('a partial failure shows a warning with the summary, never a plain success', async () => {
    vi.mocked(api.importConfig).mockResolvedValue({
      success: true,
      message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage"; replaced 1 dashboard, "Home". 1 picture from the file couldn\'t be added; it is listed below, under Check these.',
      notCarried: ['/icons/a.png: bad base64'],
      warning: 'Pre-update backup failed: disk full. Config saved anyway.',
      summary: { added: ['Garage'], replaced: ['Home'], renamed: [], skipped: [] }
    });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await toChoices();
    await fireEvent.click(screen.getByRole('radio', { name: /Replace/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));

    const box = await screen.findByTestId('import-warning');
    expect(box).toHaveTextContent('replaced 1 dashboard, "Home"');
    expect(box).toHaveTextContent('a.png');
    expect(box).toHaveTextContent('Pre-update backup failed');
    expect(screen.queryByTestId('import-success')).not.toBeInTheDocument();
    expect(toast.warning).toHaveBeenCalled();
    expect(toast.success).not.toHaveBeenCalled();
  });

  /** The notes' heading in box: NoticesBanner's "You may want to look at", straight before the notes' list. */
  // Review 3.6c list r7, R7-6: the same element and look as NoticesBanner's group headings (app.css .line-group):
  // a bold STRONG.line-group-heading straight over its list, both in a div.line-group.
  function expectGroupHeading(box: HTMLElement, testid: string, words: string) {
    const list = within(box).getByTestId(testid);
    const heading = list.previousElementSibling as HTMLElement | null;
    expect(heading?.tagName).toBe('STRONG');
    expect(heading?.className).toBe('line-group-heading');
    expect(heading?.textContent).toBe(words);
    expect(list.parentElement?.className).toBe('line-group');
    expect(list.parentElement?.firstElementChild).toBe(heading);
  }
  function expectNotesHeading(box: HTMLElement) {
    expectGroupHeading(box, 'import-notes', 'You may want to look at');
  }

  // Controller, 2026-12-06 (review 3.6c list r5, R5-4; R29 severity): an import whose only notes need nothing from the
  // admin (a folder made bigger) is a success, with its notes, never the amber "not everything succeeded" box.
  it('a folder made bigger is a note with the success, not a warning', async () => {
    const line = 'Dashboard "Garage", tab "Main": the folder "Media" was too narrow for HOPS 3.2.0, so it is now wider. Nothing was lost. Nothing to do, but you may want to look at its tab and tidy it.';
    vi.mocked(api.importConfig).mockResolvedValue({
      success: true,
      message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage"; skipped 1 dashboard, "Home". 1 folder was made bigger to fit what is in it; it is listed below, under You may want to look at.',
      notCarried: [],
      changes: [line],
      summary: { added: ['Garage'], replaced: [], renamed: [], skipped: ['Home'] }
    });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await toChoices();
    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    const box = await screen.findByTestId('import-success');
    expect(within(box).getByTestId('import-notes')).toHaveTextContent(line);
    // Review 3.6c list r6, R6-3: under their own heading, NoticesBanner's words, never as more summary lines.
    expectNotesHeading(box);
    expect(within(box).queryByTestId('import-summary')).not.toBeInTheDocument();
    expect(screen.queryByTestId('import-warning')).not.toBeInTheDocument();
    expect(toast.success).toHaveBeenCalled();
    expect(toast.warning).not.toHaveBeenCalled();
  });

  it('a folder made bigger beside a real problem is listed under its own heading, not under Check these', async () => {
    const line = 'Dashboard "Garage", tab "Main": the folder "Media" was too narrow for HOPS 3.2.0, so it is now wider. Nothing was lost. Nothing to do, but you may want to look at its tab and tidy it.';
    vi.mocked(api.importConfig).mockResolvedValue({
      success: true,
      message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage"; skipped 1 dashboard, "Home". 1 folder was made bigger to fit what is in it; it is listed below, under You may want to look at. 1 picture from the file couldn\'t be added; it is listed below, under Check these.',
      notCarried: ['/icons/a.png: bad base64'],
      changes: [line],
      summary: { added: ['Garage'], replaced: [], renamed: [], skipped: ['Home'] }
    });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await toChoices();
    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    const box = await screen.findByTestId('import-warning');
    expect(box).toHaveTextContent('a.png');
    // Review 3.6c list r6, R6-3: a nothing-to-do line is never shown as a problem.
    expect(within(box).getByTestId('import-problems')).toHaveTextContent('a.png');
    expect(within(box).getByTestId('import-problems')).not.toHaveTextContent('too narrow for HOPS 3.2.0');
    expect(within(box).getByTestId('import-notes')).toHaveTextContent(line);
    expectNotesHeading(box);
    expectGroupHeading(box, 'import-problems', 'Check these');
  });

  // Review 3.6c list r9, R9-1 (R29 severity; R2's other side, no false alarm): a setting HOPS doesn't know, with
  // nothing the admin sees changed, makes the import a success, the line under Nothing to do, never Check these.
  it('a setting HOPS does not know is under Nothing to do, and the import is a success', async () => {
    const line = "Dashboard \"Garage\": 1 setting HOPS doesn't know wasn't kept: \"mood\" (tab \"Main\"). Nothing you see has changed. Nothing to do.";
    vi.mocked(api.importConfig).mockResolvedValue({
      success: true,
      message: "From a HOPS 3.2.0 export: added 1 dashboard, \"Garage\"; skipped 1 dashboard, \"Home\". 1 dashboard has settings HOPS doesn't know, kept as they were; it is listed below, under Nothing to do.",
      notCarried: [],
      changesNothingToDo: [line],
      summary: { added: ['Garage'], replaced: [], renamed: [], skipped: ['Home'] }
    });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await pickFile();
    await screen.findByTestId('import-rows');
    const rows = screen.getAllByTestId('import-row');

    await fireEvent.click(within(rows[0]).getByRole('radio', { name: /^Skip/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    const box = await screen.findByTestId('import-success');
    expect(within(box).getByTestId('import-nothing-to-do')).toHaveTextContent(line);
    expectGroupHeading(box, 'import-nothing-to-do', 'Nothing to do');
    expect(within(box).queryByTestId('import-problems')).not.toBeInTheDocument();
    expect(screen.queryByTestId('import-warning')).not.toBeInTheDocument();
    expect(toast.success).toHaveBeenCalled();
    expect(toast.warning).not.toHaveBeenCalled();
  });

  // Review 3.6c list r10, R10-2: a file whose only HOPS 2 setting needs nothing is a success: the green box, its line
  // under Nothing to do, the success toast.
  it('a HOPS 2 setting that needs nothing is under Nothing to do, and the import is a success', async () => {
    const hotkey = 'Settings: HOPS 2\'s "Search hotkey" was "k". HOPS 3 always opens Search with the / key, so "k" no longer does. Nothing to do.';
    vi.mocked(api.importConfig).mockResolvedValue({
      success: true,
      message: 'From a HOPS 2 export: added 1 dashboard, "Garage". 1 of HOPS 2\'s settings in the file has no place in HOPS 3 and changes nothing you see; it is listed below, under Nothing to do.',
      notCarried: [], v2NothingToDo: [hotkey],
      summary: { added: ['Garage'], replaced: [], renamed: [], skipped: ['Home'] }
    });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await toChoices();
    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    const box = await screen.findByTestId('import-success');
    expect(within(box).getByTestId('import-nothing-to-do')).toHaveTextContent(hotkey);
    expectGroupHeading(box, 'import-nothing-to-do', 'Nothing to do');
    expect(screen.queryByTestId('import-warning')).not.toBeInTheDocument();
    expect(toast.success).toHaveBeenCalled();
    expect(toast.warning).not.toHaveBeenCalled();
  });

  // Review 3.6c list r9, R9-1: the amber box shows all three groups, in order, each only when it has lines.
  it('the amber box shows Check these, You may want to look at and Nothing to do, in that order', async () => {
    vi.mocked(api.importConfig).mockResolvedValue({
      success: true, message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage".', notCarried: ['/icons/a.png: bad base64'],
      changes: ['The tile "A" on dashboard "Garage" (was "custom") is now Medium.'],
      changesNothingToDo: ['Dashboard "Garage": 1 setting HOPS doesn\'t know wasn\'t kept: "mood". Nothing you see has changed. Nothing to do.']
    });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await toChoices();
    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    const box = await screen.findByTestId('import-warning');
    expect([...box.querySelectorAll('.line-group-heading')].map((h) => h.textContent)).toEqual(['Check these', 'You may want to look at', 'Nothing to do']);
    expect(within(box).getByTestId('import-notes')).toHaveTextContent('The tile "A" on dashboard "Garage" (was "custom") is now Medium.');
  });

  // Review 3.6c list r19, R19-3 (tenet 12, UI rulebook §30; About HOPS and Manage categories): a result only shows
  // information, so the dialog has no footer then (no empty band under the card), only the ×; before a result the
  // footer holds Cancel and Import.
  it('after a result, green or amber, the dialog has no footer, only the ×; before one the footer holds Cancel and Import', async () => {
    for (const notCarried of [[], ['/icons/a.png: bad']]) {
      vi.mocked(api.importConfig).mockResolvedValueOnce({ success: true, message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage".', notCarried });
      const { unmount } = render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
      await toChoices();
      const dlg = screen.getByRole('dialog');
      const before = dlg.querySelector('.modal-footer');
      expect(before).not.toBeNull();
      expect(within(before as HTMLElement).getByRole('button', { name: /^Cancel$/ })).toBeTruthy();
      expect(within(before as HTMLElement).getByRole('button', { name: /^Import$/ })).toBeTruthy();
      await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
      await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
      await screen.findByTestId(notCarried.length ? 'import-warning' : 'import-success');
      expect(dlg.querySelector('.modal-footer')).toBeNull();
      expect(dlg.querySelector('.modal-header .close-btn')).not.toBeNull();
      unmount();
    }
  });

  // Review 3.6c list r9, R9-2 (tenet 12, R10; owner O1): both result boxes are HOPS's one card look,
  // .status-banner.boxed (green: its tone-success), a bold title first, the summary in the page's own colour; the
  // dialog has no box colours of its own.
  it('both result boxes are the shared card, with a bold title first and no colour of their own', async () => {
    vi.mocked(api.importConfig).mockResolvedValueOnce({ success: true, message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage".', notCarried: [] });
    const { unmount } = render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await toChoices();
    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    const green = await screen.findByTestId('import-success');
    expect(green.className).toMatch(/\bstatus-banner\b/);
    expect(green.classList.contains('boxed')).toBe(true);
    expect(green.classList.contains('tone-success')).toBe(true);
    const gTitle = green.querySelector('div > strong')!;
    expect(gTitle.textContent).toBe('Imported');
    expect(gTitle.parentElement!.firstElementChild).toBe(gTitle);
    expect(gTitle.nextElementSibling?.tagName).toBe('P');
    expect(gTitle.nextElementSibling?.textContent).toBe('From a HOPS 3.2.0 export: added 1 dashboard, "Garage".');
    unmount();

    vi.mocked(api.importConfig).mockResolvedValueOnce({ success: true, message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage".', notCarried: ['/icons/a.png: bad'] });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await toChoices();
    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    const amber = await screen.findByTestId('import-warning');
    expect(amber.classList.contains('status-banner')).toBe(true);
    expect(amber.classList.contains('boxed')).toBe(true);
    expect(amber.classList.contains('tone-success')).toBe(false);
    const aTitle = amber.querySelector('div > strong')!;
    expect(aTitle.textContent).toBe('Imported, but not everything succeeded');
    expect(aTitle.parentElement!.firstElementChild).toBe(aTitle);

    const src = readFileSync(fileURLToPath(new URL(componentFile, import.meta.url)), 'utf8');
    expect(src).not.toMatch(/\.alert(-success|-warning)?\s*[{,:]/);
    expect(src).not.toMatch(/class="alert alert-(success|warning)/);
  });

  it('replacing a dashboard that is being edited (open session or parked draft) is refused with the reason; nothing is imported (audit #4)', async () => {
    const { config } = await import('#lib/stores/config.ts');
    const { begin, apply, park, setOtherTabsEditing, resetEditSessionForTests } = await import('#lib/stores/editSession.ts');
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 2, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [] }] }] } as never);
    try {
      setOtherTabsEditing(() => new Set(['d1']));
      render(ImportModal, { props: { onClose: vi.fn() } });
      await toChoices();
      await fireEvent.click(screen.getByRole('radio', { name: /Replace/ }));
      await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
      expect(await screen.findByTestId('import-error')).toHaveTextContent(
        'Not imported: "Home" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then import.'
      );
      setOtherTabsEditing(null);
      begin('d1');
      apply('Change', (d) => ({ ...d, name: 'Unsaved' }));
      expect(park()).toBe(true);
      await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
      expect(screen.getByTestId('import-error')).toHaveTextContent(
        'Not imported: you still have unsaved changes to "Home", kept from before you were signed out. Open "Home" and click the pencil in the top bar to save them, or click Discard at the top of this page (close any open dialog first), then import.'
      );
      expect(api.importConfig).not.toHaveBeenCalled();
      // Keep both writes nothing to Home, so it goes ahead.
      vi.mocked(api.importConfig).mockResolvedValue({ success: true, message: 'ok', notCarried: [] } as never);
      await fireEvent.click(screen.getByRole('radio', { name: /Keep both/ }));
      await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
      await vi.waitFor(() => expect(api.importConfig).toHaveBeenCalled());
    } finally {
      setOtherTabsEditing(null);
      resetEditSessionForTests();
      config.set(null);
    }
  });

  // HOPS answers a choice that clashes with a dashboard here, or one changed since the file was checked, with 409 (as
  // every conflict in HOPS): the dialog shows HOPS's own words and what to do, never a bare status, and keeps the rows.
  it('an import refused as changed since the file was checked (409) shows HOPS\'s words in the dialog', async () => {
    const words = 'Couldn\'t import the file, nothing was changed: the dashboard "Home" was changed since the file was checked, so it wasn\'t replaced. Click Cancel, then on Settings › Dashboards click Import, choose the file and make your choices again.';
    vi.mocked(api.importConfig).mockRejectedValue(httpError(words, 409));
    const onImportSuccess = vi.fn();
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess } });
    await toChoices();
    await fireEvent.click(screen.getByRole('radio', { name: /Replace/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    expect(await screen.findByTestId('import-error')).toHaveTextContent(words);
    expect(screen.queryByTestId('import-success')).not.toBeInTheDocument();
    expect(onImportSuccess).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledWith('Not imported — see the message in the Import dialog.');
  });

  // Task 9.28, R30-1 (A30-2): HOPS's sign-in page has just taken the dialog's place, so nothing can point at it.
  it("a sign-in that ended as the import ran: the toast gives the reason, never a dialog that has gone", async () => {
    vi.mocked(api.importConfig).mockRejectedValue(httpError(SIGNED_OUT_TEXT, 401));
    vi.mocked(toast.error).mockClear();
    render(ImportModal, { props: { onClose: vi.fn() } });
    await toChoices();
    await fireEvent.click(screen.getByRole('radio', { name: /Replace/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    await vi.waitFor(() => expect(toast.error).toHaveBeenCalledTimes(1));
    expect(toast.error).toHaveBeenCalledWith(`Not imported: ${SIGNED_OUT_TEXT}`);
  });

  it('a refused file says why, Import is off and says why, and nothing is imported', async () => {
    vi.mocked(api.previewImport).mockRejectedValue(
      httpError('Not imported: this file is a HOPS backup (the whole app), not a dashboard export.', 400)
    );
    render(ImportModal, { props: { onClose: vi.fn() } });
    await pickFile();
    expect(await screen.findByTestId('import-refused')).toHaveTextContent('HOPS backup');
    expect(screen.getByRole('button', { name: /^Import$/ })).toBeDisabled();
    expect(screen.getByTestId('import-off-why')).toHaveTextContent("Import is off: HOPS can't import this file");
    expect(api.importConfig).not.toHaveBeenCalled();
  });

  // Task 9.30, A30-2: the sign-in ran out before the file was read. HOPS never looked at the file, so nothing says it is
  // the file's fault, and nothing offers an import that can't work either.
  it('a sign-in that ended is said as that, never as a file HOPS refused', async () => {
    vi.mocked(api.previewImport).mockRejectedValue(httpError(SIGNED_OUT_TEXT, 401));
    render(ImportModal, { props: { onClose: vi.fn() } });
    await pickFile();
    expect(await screen.findByTestId('import-error')).toHaveTextContent(SIGNED_OUT_TEXT);
    expect(screen.queryByTestId('import-refused')).not.toBeInTheDocument();
    expect(screen.queryByTestId('import-off-why')).not.toBeInTheDocument();
    expect(screen.queryByTestId('import-preview-failed')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Import$/ })).toBeDisabled();
  });

  it('a new dashboard can be skipped too, and skipping all of them imports nothing', async () => {
    vi.mocked(api.importConfig).mockResolvedValue({ success: true, message: 'ok', notCarried: [] });
    render(ImportModal, { props: { onClose: vi.fn() } });
    await toChoices();
    const garage = screen.getAllByTestId('import-row')[1];
    const add = within(garage).getByRole('radio', { name: /^Add/ });
    expect(add).toBeChecked(); // Add is the default for a new name
    await fireEvent.click(within(garage).getByRole('radio', { name: /^Skip/ }));
    const go = screen.getByRole('button', { name: /^Import$/ });
    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Skip/ }));
    expect(go).toBeDisabled();
    expect(screen.getByTestId('import-nothing')).toHaveTextContent('Nothing would be imported');

    await fireEvent.click(within(screen.getAllByTestId('import-row')[0]).getByRole('radio', { name: /^Replace/ }));
    expect(go).toBeEnabled();
    expect(screen.queryByTestId('import-nothing')).not.toBeInTheDocument();
    await fireEvent.click(go);
    await screen.findByTestId('import-success');
    expect(vi.mocked(api.importConfig).mock.calls[0][1]).toMatchObject({ choices: ['replace', 'skip'], targets: ['d1', ''] });
  });

  it("a preview that couldn't be made is said, never shown as nothing to import, and Import stays on", async () => {
    vi.mocked(api.previewImport).mockRejectedValue(new Error('Failed to fetch'));
    vi.mocked(api.importConfig).mockResolvedValue({ success: true, message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Home".', notCarried: [] });
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await pickFile();
    const box = await screen.findByTestId('import-preview-failed');
    expect(box).toHaveTextContent("HOPS couldn't show what this file will bring in");
    expect(box).toHaveTextContent('Failed to fetch');
    expect(box).toHaveTextContent('You can still import it');
    expect(screen.queryByTestId('import-preview')).not.toBeInTheDocument();
    const go = screen.getByRole('button', { name: /^Import$/ });
    expect(go).toBeEnabled();
    await fireEvent.click(go);
    await screen.findByTestId('import-success');
    // No preview, so no choices: HOPS checks the file again and adds clashes beside yours.
    expect(vi.mocked(api.importConfig).mock.calls[0][1]).toEqual({ autoMatchIcons: true });
  });

  it('no other file can be chosen while one is imported, so what went wrong is always about the file shown (R24-2)', async () => {
    vi.mocked(api.previewImport).mockResolvedValue({ ...preview, dashboards: [preview.dashboards[1]] });
    let fail: (e: Error) => void = () => {};
    vi.mocked(api.importConfig).mockReturnValue(new Promise((_, rej) => { fail = rej; }));
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await pickFile();
    await screen.findByTestId('import-rows');
    const another = () => screen.getByRole('button', { name: 'Choose another file' });
    expect(another()).toBeEnabled();
    await fireEvent.click(screen.getByRole('button', { name: /^Import$/ }));
    await vi.waitFor(() => expect(api.importConfig).toHaveBeenCalledTimes(1));
    expect(another()).toBeDisabled();
    fail(httpError("Couldn't import the file, nothing was changed: the disk is full.", 507));
    expect(await screen.findByTestId('import-error')).toHaveTextContent('nothing was changed: the disk is full.');
    expect(screen.getByTestId('import-chosen-file')).toHaveTextContent('conf.json');
    expect(another()).toBeEnabled();
  });

  it('the chosen file is a chip with its size and ×; removing it clears the reading', async () => {
    render(ImportModal, { props: { onClose: vi.fn() } });
    await toChoices();
    const chip = screen.getByTestId('import-chosen-file');
    expect(chip).toHaveTextContent('conf.json (2 bytes)');
    await fireEvent.click(within(chip).getByRole('button', { name: 'Remove conf.json' }));
    expect(screen.queryByTestId('import-rows')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Import$/ })).toBeDisabled();
  });
});

// What HOPS makes of a file before importing it (Task 144): the kind, what comes in, the icons, and
// what is left out, one line each.
describe('ImportModal preview', () => {
  const homer = {
    preview: true as const,
    kind: 'A Homer file',
    counts: { dashboards: 1, tabs: 1, folders: 3, tiles: 8, notes: 1, fontAwesome: 7, otherIcons: 0, generic: 0, links: 2 },
    dashboards: [{ index: 0, name: 'Demo dashboard', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null }],
    notCarried: [
      'Not brought in: tags on 5 tiles: Get started, Configuration, Theming, Smart cards, Dashboard icons.',
      "Not brought in: Homer's theme and colours, footer and logo."
    ]
  };
  const dashy = {
    preview: true as const,
    kind: 'A Dashy file',
    counts: { dashboards: 1, tabs: 1, folders: 2, tiles: 8, notes: 0, fontAwesome: 4, otherIcons: 1, generic: 3, links: 2 },
    dashboards: [{ index: 0, name: 'Dashy', path: '/home', tabs: 1, copyBackgrounds: 0, copyIcons: 0, clash: null, addsAs: '/home is already taken by your dashboard "Home", so it will be "Dashy (2)" at /home-2.' }],
    notCarried: ['2 icons used the solid style: the regular style isn\'t in Font Awesome Free: Docs, Support.']
  };

  it('renders a Homer file: kind, counts, Font Awesome icons, and each left-out line on its own', async () => {
    vi.mocked(api.previewImport).mockResolvedValue(homer);
    render(ImportModal, { props: { onClose: vi.fn() } });
    await pickFile();
    expect(await screen.findByTestId('import-kind')).toHaveTextContent('A Homer file');
    const bring = screen.getByTestId('import-bring-in');
    // Review 3.6c list r10, R10-10 (R7): the names in double quotes.
    expect(bring).toHaveTextContent('1 dashboard: "Demo dashboard"');
    expect(bring).toHaveTextContent('1 tab, 3 folders and 8 tiles, 1 of them a note');
    expect(bring).toHaveTextContent("2 links from the page's header, as tiles in a Links folder");
    expect(bring).toHaveTextContent('7 icons from Font Awesome, which is built into HOPS');
    const left = within(screen.getByTestId('import-leave-out')).getAllByRole('listitem');
    expect(left.map((l) => l.textContent)).toEqual(homer.notCarried);
    expect(api.importConfig).not.toHaveBeenCalled();
  });

  it('renders a Dashy file, with the plain icons and where a taken address goes', async () => {
    vi.mocked(api.previewImport).mockResolvedValue(dashy);
    render(ImportModal, { props: { onClose: vi.fn() } });
    await pickFile();
    expect(await screen.findByTestId('import-kind')).toHaveTextContent('A Dashy file');
    const bring = screen.getByTestId('import-bring-in');
    expect(bring).toHaveTextContent('8 tiles');
    expect(bring).toHaveTextContent('2 links');
    // Owner O3 (review 3.6c list r10, R10-11): HOPS's fallback icon is "the plain icon" everywhere.
    expect(bring).toHaveTextContent('3 tiles with the plain icon (Auto-match icons looks for a better one by their names when you import)');
    expect(screen.getByTestId('import-row-moves')).toHaveTextContent('/home is already taken by your dashboard "Home", so it will be "Dashy (2)" at /home-2.');
    expect(screen.getByRole('button', { name: /^Import$/ })).toBeEnabled();
  });

  it("renders the PowerShell-wrapped file as HOPS can't import it, saying why", async () => {
    vi.mocked(api.previewImport).mockRejectedValue(
      httpError(
        'Not imported: this file has PowerShell lines wrapped around it (first and last lines). Delete those 2 lines, or run it in PowerShell to make the real file, then import that. Nothing was imported.',
        400
      )
    );
    render(ImportModal, { props: { onClose: vi.fn() } });
    await pickFile();
    expect(await screen.findByTestId('import-refused')).toHaveTextContent('PowerShell lines wrapped around it');
    expect(screen.queryByTestId('import-preview')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Import$/ })).toBeDisabled();
  });

  it('a file HOPS reads as empty says so, and Import is off with the reason (review I5)', async () => {
    vi.mocked(api.previewImport).mockRejectedValue(
      httpError('Not imported: HOPS read this Homer file, but it is empty: it has no services with links in them, no header links and no message, so there is nothing to import. Nothing was imported.', 400)
    );
    render(ImportModal, { props: { onClose: vi.fn() } });
    await pickFile();
    expect(await screen.findByTestId('import-refused')).toHaveTextContent('it is empty: it has no services with links');
    expect(screen.getByRole('button', { name: /^Import$/ })).toBeDisabled();
    expect(screen.getByTestId('import-off-why')).toHaveTextContent('Import is off');
  });

  it('a reading with no tiles is never "everything comes across": Import is off', async () => {
    vi.mocked(api.previewImport).mockResolvedValue({
      ...homer,
      counts: { ...homer.counts, folders: 0, tiles: 0, notes: 0, fontAwesome: 0, links: 0 },
      notCarried: []
    });
    render(ImportModal, { props: { onClose: vi.fn() } });
    await pickFile();
    expect(await screen.findByTestId('import-refused')).toHaveTextContent('there is nothing in it to import');
    expect(screen.queryByTestId('import-leave-out-none')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Import$/ })).toBeDisabled();
  });

  // Task 155 fix round 1 (I3): pictures on other sites are copied in as the file is imported, which
  // takes longer: the preview says how many, and the dialog says so while it imports.
  it('says how many pictures will be copied in, and that it is copying them while it imports', async () => {
    let finish: (v: unknown) => void = () => {};
    vi.mocked(api.importConfig).mockReturnValue(new Promise((res) => (finish = res)) as never);
    vi.mocked(api.previewImport).mockResolvedValue({
      ...preview,
      dashboards: [{ ...preview.dashboards[1], copyBackgrounds: 3, copyIcons: 5 }],
      counts: { tabs: 1, folders: 0, tiles: 2, notes: 0, fontAwesome: 0, otherIcons: 0, generic: 0, links: 0 },
      copyIn: { backgrounds: 3, icons: 5 }
    } as never);
    render(ImportModal, { props: { onClose: vi.fn(), onImportSuccess: vi.fn() } });
    await pickFile();
    expect((await screen.findByTestId('import-copy-in')).textContent).toBe('3 backgrounds and 5 icons at web addresses on other sites: HOPS tries once to copy each into HOPS, and removes any it can\'t (listed on Settings › Database › Removed pictures)');
    await fireEvent.click(screen.getByTestId('import-confirm'));
    expect((await screen.findByTestId('import-copying')).textContent).toBe('Importing and copying 8 pictures into HOPS…');
    finish({ success: true, message: 'ok', notCarried: [], summary: { added: ['Garage'], replaced: [], renamed: [], skipped: [] } });
  });

  // A24-3: the import goes on whatever the dialog does, and its result (what was left out) is said only here.
  it.each([
    ['ends with something left out', true],
    ['is refused', false]
  ])('while it imports it cannot be closed (Cancel, ×, Escape, a click outside); it can once the import %s', async (_, works) => {
    let finish: (v: unknown) => void = () => {};
    let fail: (e: unknown) => void = () => {};
    vi.mocked(api.importConfig).mockReturnValue(new Promise((res, rej) => { finish = res; fail = rej; }) as never);
    vi.mocked(api.previewImport).mockResolvedValue({ ...preview, dashboards: [preview.dashboards[1]] } as never);
    const onClose = vi.fn();
    render(ImportModal, { props: { onClose, onImportSuccess: vi.fn() } });
    await pickFile();
    await screen.findByTestId('import-rows');
    const cancel = () => screen.getByRole('button', { name: 'Cancel' }) as HTMLButtonElement;
    expect(cancel().disabled).toBe(false);
    await fireEvent.click(screen.getByTestId('import-confirm'));

    const tryToClose = async () => {
      screen.getByRole('button', { name: /^Close/ }).click();
      await fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
      await fireEvent.click(document.querySelector('.modal-backdrop')!);
    };
    await tryToClose();
    expect(onClose).not.toHaveBeenCalled();
    expect(cancel().disabled).toBe(true);

    if (works) {
      finish({ success: true, message: 'From a HOPS 3.2.0 export: added 1 dashboard, "Garage".', notCarried: ['A picture was left out'], summary: { added: ['Garage'], replaced: [], renamed: [], skipped: [] } });
      expect(await screen.findByTestId('import-warning')).toHaveTextContent('A picture was left out');
    } else {
      fail(new Error("Not imported: HOPS couldn't be reached."));
      expect(await screen.findByTestId('import-error')).toHaveTextContent("Not imported: HOPS couldn't be reached.");
      expect(cancel().disabled).toBe(false);
    }
    await tryToClose();
    expect(onClose).toHaveBeenCalled();
  });
});
