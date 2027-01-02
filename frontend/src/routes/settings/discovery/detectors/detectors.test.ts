import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/stores/auth.ts', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('#lib/stores/confirmModal.ts', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getDiscoveryCategories: vi.fn(),
  listDetectors: vi.fn(),
  createDetector: vi.fn(),
  saveDetector: vi.fn(),
  switchDetector: vi.fn(),
  deleteDetector: vi.fn(),
  resetDetector: vi.fn(),
  keepChangedDetector: vi.fn(),
  resetAllDetectors: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import { categoryList } from '../../../../test/discoveryCategoryFixture';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

// A detector as the list answer carries it (ListedDetector): a built-in one by default.
function det(over: Record<string, unknown> = {}) {
  return {
    ref: 'core/pihole', id: 1, builtIn: true, changed: false, outOfDate: false,
    name: 'Pi-hole', description: '', icon: '', category: 'dns', urlPath: '', confidence: 'high', enabled: true,
    ports: [80], rules: {}, nothingToMatch: false, anyPort: false, ...over,
  };
}
const answer = (detectors: unknown[], icons: unknown[] = []) => ({ detectors, icons });
const changedAndOutOfDate = (over: Record<string, unknown> = {}) =>
  det({ changed: true, outOfDate: true, builtInNow: det(), ...over });

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  m.listDetectors.mockResolvedValue(answer([det()]));
  m.getDiscoveryCategories.mockResolvedValue(categoryList());
});

describe('Manage detectors', () => {
  it('the form has the five pattern and certificate fields', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    for (const l of ['Page text patterns', 'Title patterns', 'Header patterns', 'Certificate names', 'Certificate patterns']) {
      expect(await screen.findByLabelText(new RegExp(l))).toBeTruthy();
    }
  });

  it("the list and the form name the things to match a site by as the refusal does, never \"signatures\" (review 3.7b N11)", async () => {
    render(Page);
    expect(await screen.findByRole('columnheader', { name: 'Things to match' })).toBeTruthy();
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    const group = await screen.findByRole('group', { name: /^Things to match/ });
    expect(group.querySelector('legend')?.textContent).toMatch(/^Things to match \* — at least 1 across these$/);
    expect(document.body.textContent).not.toMatch(/signature/i);
  });

  it('the hints under the fields say each rule as its refusal does: plain words, field labels (review 3.7b R2)', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    const hint = (label: RegExp) => screen.getByLabelText(label).parentElement?.querySelector('.hint')?.textContent;
    const limits = 'At least 4 characters and at most 200 each, up to 20 lines.';
    expect(hint(/^Ports/)).toBe('Separate them with commas or spaces, for example 80, 443. Each port is a number from 1 to 65535, listed only once.');
    expect(hint(/^Page to open/)).toBe('The page the tile opens. It starts with /. Leave it empty for the main page.');
    expect(hint(/^Extra pages to check/)).toBe('Pages to check when the main page doesn\'t match. Each starts with / and can\'t contain "..". Optional.');
    expect(hint(/^Page text contains/)).toBe('Exact text (capitals matter) found in the page. At least 4 characters each.');
    expect(hint(/^Title contains/)).toBe('Text in the page\'s title (capitals ignored). At least 3 characters each.');
    expect(hint(/^Page text patterns/)).toBe(
      `Patterns (regular expressions, a text-matching language) matched against the page's text, capitals ignored. ${limits} ` +
      'A pattern that matches every page, such as .*, is refused.');
    expect(hint(/^Title patterns/)).toBe(`Patterns matched against the page's title, capitals ignored. ${limits}`);
    expect(hint(/^Header patterns/)).toBe(
      "Each line is a header's name, a colon, then a pattern for its value, such as server: nginx. " +
      'Each pattern has at least 4 characters and at most 200, up to 20 lines. ' +
      'To match a header being there at all, use "Response headers present".');
    expect(hint(/^Certificate names/)).toBe(
      `Text found in the names in the site's HTTPS certificate (capitals ignored). ${limits} ` +
      'A certificate match on its own gives medium confidence.');
    expect(hint(/^Certificate patterns/)).toBe(
      `Patterns matched against the names in the site's HTTPS certificate, capitals ignored. ${limits}`);
    const all = Array.from(document.querySelectorAll('.hint')).map((h) => h.textContent).join(' ');
    expect(all).not.toMatch(/\bchars\b|regexp|<title>|\bMin\b|Same limits|common name/);
  });

  it('a client-detected bad pattern is shown inline and nothing is sent', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    await fireEvent.input(await screen.findByLabelText(/^Name/), { target: { value: 'X app' } });
    await fireEvent.input(screen.getByLabelText(/^Ports/), { target: { value: '80' } });
    await fireEvent.input(screen.getByLabelText(/Page text patterns/), { target: { value: '.*' } });
    await fireEvent.click(screen.getByRole('button', { name: /Create/ }));
    // The server's words for the same rule (one wording, review 3.7b M2).
    expect((await screen.findByText(/^Couldn't save the detector.*matches every page/)).textContent).toBe(
      'Couldn\'t save the detector, nothing was changed: ".*" in "Page text patterns" matches every page, so it would ' +
      'recognise any site. Make it match something in particular, then save.');
    expect(m.createDetector).not.toHaveBeenCalled();
  });

  it("a save the server refuses shows the server's reason inline and keeps the form open", async () => {
    m.createDetector.mockRejectedValue(new Error('server refused: pattern is bad'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    await fireEvent.input(await screen.findByLabelText(/^Name/), { target: { value: 'X app' } });
    await fireEvent.input(screen.getByLabelText(/^Ports/), { target: { value: '80' } });
    await fireEvent.input(screen.getByLabelText(/Page text patterns/), { target: { value: 'pi-?hole' } });
    await fireEvent.click(screen.getByRole('button', { name: /Create/ }));
    expect(await screen.findByText('server refused: pattern is bad')).toBeTruthy();
    expect(screen.getByLabelText(/Page text patterns/)).toBeTruthy();
  });

  it('flags an override whose built-in changed, with Compare, Keep mine and Reset to built-in', async () => {
    m.listDetectors.mockResolvedValue(answer([changedAndOutOfDate({ rules: { 'body-pattern': ['mine-body'] },
      builtInNow: det({ rules: { 'body-pattern': ['new-builtin-pattern'] } }) })]));
    render(Page);
    expect(await screen.findByText(/Updated in this version since you customised it/)).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: /Compare/ }));
    expect(await screen.findByText('new-builtin-pattern')).toBeTruthy();
    expect(screen.getByText('mine-body')).toBeTruthy();
  });

  // Task 9.32, A32-4: a copy of QNAP made in 3.1.0, whose built-in differs in 3.2.0 by its icon's stored name alone. The
  // upgrade gives the copy the same pointer; the tables list its ports in number order, the built-in in its own.
  const QNAP_RULES = { path: ['/cgi-bin/'], 'title-contains': ['QNAP', 'Turbo NAS'], 'header-key': ['Server: QNAP'] };
  const qnap = (over: Record<string, unknown> = {}) =>
    det({ ref: 'core/qnap', name: 'QNAP', description: 'QNAP NAS', icon: 'app:qnap', category: 'storage', ports: [80, 443, 8080, 8081, 5000], rules: QNAP_RULES, ...over });
  const myQnap = (over: Record<string, unknown> = {}) => qnap({ changed: true, outOfDate: true, builtInNow: qnap(),
    name: 'Cellar NAS', ports: [80, 443, 5000, 8080, 8081], rules: { ...QNAP_RULES, 'header-key': ['server: qnap'] }, ...over });
  const SAME_FINDING = 'What HOPS finds the app by (its ports, pages and things to match) is the same in both, so you can keep yours.';
  /** Compare's rows: label → the two lists as shown (the built-in's, yours), and whether they are marked as differing. */
  async function compareRows() {
    await fireEvent.click(await screen.findByRole('button', { name: 'Compare' }));
    const dialog = await screen.findByRole('dialog');
    return Object.fromEntries(Array.from(dialog.querySelectorAll('.compare-label')).map((l) => {
      const theirs = l.nextElementSibling!, mine = theirs.nextElementSibling!;
      return [l.textContent, [theirs, mine].map((u) => Array.from(u.querySelectorAll('li')).map((x) => x.textContent).join(' | ')).concat(mine.classList.contains('differs') ? 'differs' : 'same')];
    }));
  }

  it('Compare shows your own changes too (name, icon, category…), and says when what finds the app is the same (3.1.0 to 3.2.0)', async () => {
    m.listDetectors.mockResolvedValue(answer([myQnap()]));
    render(Page);
    expect(await screen.findByText(/Updated in this version since you customised it/)).toBeTruthy(); // the mark stays (owner, 2026-12-11)
    const rows = await compareRows();
    expect(rows).toMatchObject({
      Name: ['QNAP', 'Cellar NAS', 'differs'],
      Description: ['QNAP NAS', 'QNAP NAS', 'same'],
      Icon: ['Dashboard icon: qnap', 'Dashboard icon: qnap', 'same'],
      Category: ['Storage', 'Storage', 'same'],
      Confidence: ['High', 'High', 'same'],
      Ports: ['80 | 443 | 5000 | 8080 | 8081', '80 | 443 | 5000 | 8080 | 8081', 'same'],
      'Response headers present': ['server: qnap', 'server: qnap', 'same'],
    });
    expect(rows['Page to open']).toBeUndefined(); // neither has one
    expect(screen.getByText(SAME_FINDING)).toBeTruthy();
  });

  it('Compare: a difference in what finds the app is marked, and nothing says it is the same; an icon of yours is named', async () => {
    m.listDetectors.mockResolvedValue(answer(
      [myQnap({ icon: 'yours:7', category: 'media', urlPath: '/admin', confidence: 'medium', rules: { ...QNAP_RULES, 'title-contains': ['QNAP'] } })],
      [{ ref: 'yours:7', name: 'My NAS', address: '/pictures/nas.png' }]));
    render(Page);
    expect(await compareRows()).toMatchObject({
      Icon: ['Dashboard icon: qnap', 'Your icon: My NAS', 'differs'],
      Category: ['Storage', 'Media', 'differs'],
      'Page to open': ['none', '/admin', 'differs'],
      Confidence: ['High', 'Medium', 'differs'],
      'Title contains': ['QNAP | Turbo NAS', 'QNAP', 'differs'],
    });
    expect(screen.queryByText(SAME_FINDING)).toBeNull();
  });

  it('Compare: a built-in symbol is named in words, and the same name from 2 icon sets is still marked as a difference (Task 9.98)', async () => {
    m.listDetectors.mockResolvedValue(answer([myQnap({ icon: 'fa6-solid:hard-drive', builtInNow: qnap({ icon: 'mdi:hard-drive' }) })]));
    render(Page);
    expect((await compareRows()).Icon).toEqual(['Built-in icon: hard drive', 'Built-in icon: hard drive', 'differs']);
  });

  it('Keep mine calls the keep endpoint and refreshes', async () => {
    m.listDetectors.mockResolvedValue(answer([changedAndOutOfDate()]));
    m.keepChangedDetector.mockResolvedValue({ ok: true });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Keep mine/ }));
    await waitFor(() => expect(m.keepChangedDetector).toHaveBeenCalledWith('core/pihole'));
    await waitFor(() => expect(m.listDetectors).toHaveBeenCalledTimes(2));
  });

  it('a failed Keep mine shows an error banner, not just a toast', async () => {
    m.listDetectors.mockResolvedValue(answer([changedAndOutOfDate()]));
    m.keepChangedDetector.mockRejectedValue(new Error('keep failed hard'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Keep mine/ }));
    expect((await screen.findByRole('alert')).textContent).toContain('keep failed hard');
  });

  it('Reset to built-in deletes the override', async () => {
    m.listDetectors.mockResolvedValue(answer([changedAndOutOfDate()]));
    m.resetDetector.mockResolvedValue({ ok: true });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Reset to built-in/ }));
    await waitFor(() => expect(m.resetDetector).toHaveBeenCalledWith('core/pihole'));
    expect(m.deleteDetector).not.toHaveBeenCalled();
  });

  it('a detector of yours is turned off, and deleted with its results, by its ref', async () => {
    m.listDetectors.mockResolvedValue(answer([det({ ref: 'yours:4', id: 4, builtIn: false, name: 'Lab app' })]));
    m.switchDetector.mockResolvedValue({ ok: true });
    m.deleteDetector.mockResolvedValue({ results: 2 });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Turn off detector Lab app' }));
    await waitFor(() => expect(m.switchDetector).toHaveBeenCalledWith('yours:4', false));
    await fireEvent.click(screen.getByRole('button', { name: 'Delete detector Lab app' }));
    await waitFor(() => expect(m.deleteDetector).toHaveBeenCalledWith('yours:4'));
  });

  // Owner 2026-12-12, "off really means off": a built-in that is Off is shown as one of yours is (the Off tag, the
  // dimmed row, Turn on), and every built-in has Turn off and Turn on, as yours do.
  // The row itself is never dimmed: dimmed text was too faint to read, and its Turn on looked off (A32-7).
  it('a built-in that is Off shows the Off tag and Turn on, as one of yours does; the row stays as readable as any', async () => {
    m.listDetectors.mockResolvedValue(answer([
      det({ changed: true, enabled: false }),
      det({ ref: 'yours:4', id: 4, builtIn: false, name: 'Lab app', enabled: false }),
    ]));
    render(Page);
    const turnOn = await screen.findByRole('button', { name: 'Turn on detector Pi-hole' });
    const builtIn = turnOn.closest('tbody') as HTMLElement;
    const yours = screen.getByRole('button', { name: 'Turn on detector Lab app' }).closest('tbody') as HTMLElement;
    for (const row of [builtIn, yours]) {
      expect(row.classList.contains('disabled')).toBe(false);
      expect(Array.from(row.querySelectorAll('.badge')).map((b) => b.textContent?.trim())).toContain('Off');
    }
    expect(screen.queryByRole('button', { name: 'Turn off detector Pi-hole' })).toBeNull();
  });

  // Review F1 (a): a built-in you never changed, switched off, is HOPS's own, Off: never "Customised", nothing to
  // reset, not counted by Reset all.
  it('a built-in only switched off shows Off, never Customised, with no Reset to built-in', async () => {
    m.listDetectors.mockResolvedValue(answer([det({ enabled: false })]));
    render(Page);
    const row = (await screen.findByRole('button', { name: 'Turn on detector Pi-hole' })).closest('tbody') as HTMLElement;
    const tags = Array.from(row.querySelectorAll('.badge')).map((b) => b.textContent?.trim());
    expect(tags).toContain('Off');
    expect(tags).not.toContain('Customised');
    expect(screen.queryByRole('button', { name: /Reset/ })).toBeNull();
  });

  // Review F5: a built-in is switched as one of yours is: the row changes in place, the list isn't read again (no
  // "Loading…" in its place), and the button pressed keeps the keyboard focus.
  it('a built-in is turned off and on by its ref, in place, keeping the focus', async () => {
    m.listDetectors.mockResolvedValue(answer([det()]));
    m.switchDetector.mockResolvedValue({ ok: true });
    render(Page);
    const off = await screen.findByRole('button', { name: 'Turn off detector Pi-hole' });
    const row = off.closest('tbody') as HTMLElement;
    expect(row.textContent).not.toMatch(/\bOff\b/);
    off.focus();
    await fireEvent.click(off);
    await waitFor(() => expect(m.switchDetector).toHaveBeenCalledWith('core/pihole', false));
    const on = await screen.findByRole('button', { name: 'Turn on detector Pi-hole' });
    expect(on.closest('tbody')).toBe(row);
    expect(row.textContent).toMatch(/\bOff\b/);
    expect(document.activeElement).toBe(on);
    expect(screen.queryByText('Loading…')).toBeNull();
    expect(m.listDetectors).toHaveBeenCalledTimes(1);
    await fireEvent.click(on);
    await waitFor(() => expect(m.switchDetector).toHaveBeenCalledWith('core/pihole', true));
    expect(m.listDetectors).toHaveBeenCalledTimes(1);
  });

  // Controller's decision on the re-check (2026-12-12): Reset to built-in, and Reset all, keep a built-in you changed
  // and switched off Off: the question says so, with how many (formatCount), naming them "the customised ones" (G2).
  it('Reset to built-in of a changed built-in that is Off says it stays Off', async () => {
    const ask = (await import('#lib/stores/confirmModal.ts')).confirm as unknown as ReturnType<typeof vi.fn>;
    m.listDetectors.mockResolvedValue(answer([det({ changed: true, enabled: false, builtInNow: det() })]));
    m.resetDetector.mockResolvedValue({ ok: true });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Reset Pi-hole to built-in' }));
    await waitFor(() => expect(m.resetDetector).toHaveBeenCalledWith('core/pihole'));
    expect(ask.mock.lastCall?.[0].message).toBe('Your changes to this detector will be discarded. It stays Off.');
  });

  it('Reset to built-in of a changed built-in that is On says only that your changes go', async () => {
    const ask = (await import('#lib/stores/confirmModal.ts')).confirm as unknown as ReturnType<typeof vi.fn>;
    m.listDetectors.mockResolvedValue(answer([det({ changed: true, builtInNow: det() })]));
    m.resetDetector.mockResolvedValue({ ok: true });
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Reset Pi-hole to built-in' }));
    await waitFor(() => expect(m.resetDetector).toHaveBeenCalled());
    expect(ask.mock.lastCall?.[0].message).toBe('Your changes to this detector will be discarded.');
  });

  it('Reset all says how many of the customised built-ins are Off and stay Off', async () => {
    const ask = (await import('#lib/stores/confirmModal.ts')).confirm as unknown as ReturnType<typeof vi.fn>;
    m.resetAllDetectors.mockResolvedValue({ reset: 3 });
    const list = (offs: boolean[]) => answer(offs.map((off, i) =>
      det({ ref: `core/app${i}`, name: `App ${i}`, changed: true, enabled: !off, builtInNow: det() })));
    const base = 'Every built-in detector you have customised goes back to its built-in version. Your own detectors are untouched.';
    for (const [offs, extra] of [
      [[true, false, false], ' 1 of the customised ones is Off and stays Off.'],
      [[true, true, false], ' 2 of the customised ones are Off and stay Off.'],
      [[false, false, false], ''],
    ] as [boolean[], string][]) {
      m.listDetectors.mockResolvedValue(list(offs));
      const { unmount } = render(Page);
      await fireEvent.click(await screen.findByRole('button', { name: /Reset all to built-in/ }));
      await waitFor(() => expect(ask.mock.lastCall?.[0].message).toBe(base + extra));
      unmount();
    }
  });

  it("a built-in that couldn't be turned off says so on the page, with the reason", async () => {
    m.listDetectors.mockResolvedValue(answer([det()]));
    m.switchDetector.mockRejectedValue(new Error('HOPS has no built-in detector of that name any more. Reload the page.'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Turn off detector Pi-hole' }));
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Couldn\'t turn off "Pi-hole": HOPS has no built-in detector of that name any more. Reload the page.');
  });

  it("Edit… on a built-in has the On tick box and its hint, as on one of yours", async () => {
    m.listDetectors.mockResolvedValue(answer([det({ rules: { 'title-contains': ['Pi-hole'] } })]));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Edit Pi-hole' }));
    const on = (await screen.findByRole('checkbox', { name: 'On' })) as HTMLInputElement;
    expect(on.checked).toBe(true);
    expect(on.closest('.enabled-row')?.querySelector('.hint')?.textContent).toBe(
      "A detector that is Off stays in the list but doesn't match during scans.");
  });

  it('editing a built-in one saves your copy at its ref', async () => {
    m.saveDetector.mockResolvedValue({ ref: 'core/pihole' });
    m.listDetectors.mockResolvedValue(answer([det({ rules: { 'title-contains': ['Pi-hole'] } })]));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: 'Edit Pi-hole' }));
    await fireEvent.click(await screen.findByRole('button', { name: /Save/ }));
    await waitFor(() => expect(m.saveDetector).toHaveBeenCalled());
    const [ref, input] = m.saveDetector.mock.calls[0];
    expect(ref).toBe('core/pihole');
    expect(input.rules['title-contains']).toEqual(['Pi-hole']);
    expect(m.createDetector).not.toHaveBeenCalled();
  });

  // The detector-icon test from 3.4, browser side: an icon of yours is a pointer, drawn from the entries the list sent.
  it('an icon of yours is drawn from the entry the list carries', async () => {
    m.listDetectors.mockResolvedValue(answer(
      [det({ ref: 'yours:4', id: 4, builtIn: false, name: 'Lab app', icon: 'yours:7' })],
      [{ ref: 'yours:7', address: '/api/icons/user/lab.png' }],
    ));
    const { container } = render(Page);
    await screen.findByText('Lab app');
    const img = container.querySelector('tbody[data-detector-id="yours:4"] .icon-cell img') as HTMLImageElement | null;
    expect(img?.getAttribute('src')).toContain('/api/icons/user/lab.png');
  });

  it('an app icon pointer draws the packaged picture, as drawnIcon draws it everywhere else (review 3.7a N5)', async () => {
    m.listDetectors.mockResolvedValue(answer([det({ icon: 'app:pi-hole' })]));
    const { container } = render(Page);
    await screen.findByText('Pi-hole');
    const img = container.querySelector('tbody[data-detector-id="core/pihole"] .icon-cell img') as HTMLImageElement | null;
    expect(img?.getAttribute('src')).toContain('/api/icons/dashboard/pi-hole.svg');
  });

  it('shows the nothing-to-match note', async () => {
    m.listDetectors.mockResolvedValue(answer([det({ ref: 'yours:2', id: 2, builtIn: false, name: 'Old icon app', enabled: false, nothingToMatch: true })]));
    render(Page);
    const note = await screen.findByTestId('nothing-to-match-note');
    expect(note.textContent).toBe('This detector has nothing to match any more: site icons are no longer used. Add another thing to match, or delete it.');
    // Same look as the category note (categoryNote): a small line under the cell it is about.
    expect(note.className).toContain('desc');
    expect(note.tagName).toBe('DIV');
  });

  it('a detector that also matches on any port says so under its ports, and its form says a copy keeps it (Task 110)', async () => {
    m.listDetectors.mockResolvedValue(answer([det({ ref: 'core/hops', id: 9, name: 'HOPS', category: 'other', ports: [8080], anyPort: true }), det()]));
    render(Page);
    const notes = await screen.findAllByTestId('any-port-note');
    expect(notes).toHaveLength(1);
    expect(notes[0].textContent).toBe('And any other port: HOPS knows it by how it answers');
    expect(notes[0].className).toContain('desc');
    expect(notes[0].closest('[data-detector-id]')!.getAttribute('data-detector-id')).toBe('core/hops');
    await fireEvent.click(screen.getByRole('button', { name: 'Edit HOPS' }));
    expect((await screen.findByTestId('any-port-hint')).textContent).toBe(
      'HOPS also recognises this app on any other port, by a mark only its own page has. Your copy keeps that.'
    );
  });

  it('a detector with something to match has no nothing-to-match note', async () => {
    render(Page);
    await screen.findByText('Pi-hole');
    expect(screen.queryByTestId('nothing-to-match-note')).toBeNull();
  });

  it('the summary counts patterns and certificate rules', async () => {
    m.listDetectors.mockResolvedValue(answer([det({ rules: { 'body-contains': ['aaaa'], 'body-pattern': ['bbbb', 'cccc'], 'cert-name': ['dddd'] } })]));
    render(Page);
    expect(await screen.findByText(/body × 3/)).toBeTruthy();
    expect(screen.getByText(/certificate × 1/)).toBeTruthy();
  });

  const stale = () => answer([changedAndOutOfDate({ builtInNow: det({ rules: { 'body-pattern': ['new-builtin-pattern'] } }) })]);

  it('a failed Keep mine from inside Compare shows the error inside the Compare modal', async () => {
    m.listDetectors.mockResolvedValue(stale());
    m.keepChangedDetector.mockRejectedValue(new Error('keep exploded'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Compare/ }));
    await screen.findByText('new-builtin-pattern');
    const keeps = screen.getAllByRole('button', { name: /Keep mine/ });
    await fireEvent.click(keeps[keeps.length - 1]);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('keep exploded');
    expect(screen.getByText('new-builtin-pattern')).toBeTruthy(); // still in the modal, context kept
    expect(alert.closest('#detector-compare-modal, [role="dialog"]')).not.toBeNull();
  });

  // A35-2: Keep mine or Reset to built-in is on its way: the dialog can't be closed until HOPS answers.
  for (const [name, call] of [[/Keep mine/, 'keepChangedDetector'], [/Reset to built-in/, 'resetDetector']] as const) {
    it(`Compare stays open while its ${name.source} is on its way`, async () => {
      m.listDetectors.mockResolvedValue(stale());
      let answered!: (v: unknown) => void;
      m[call].mockReturnValue(new Promise((r) => (answered = r)));
      render(Page);
      await fireEvent.click(await screen.findByRole('button', { name: /Compare/ }));
      const dlg = await screen.findByRole('dialog', { name: /^Compare/ });
      try {
        await fireEvent.click(within(dlg).getByRole('button', { name }));
        await waitFor(() => expect(m[call]).toHaveBeenCalledTimes(1));
        expect(within(dlg).getByRole('button', { name: 'Cancel' })).toBeDisabled();
        expect(within(dlg).getByRole('button', { name })).toBeDisabled();
        await fireEvent.click(within(dlg).getByRole('button', { name: /^Close/ }));
        await fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
        expect(screen.queryByText('new-builtin-pattern')).not.toBeNull();
      } finally {
        answered({ ok: true });
      }
      await waitFor(() => expect(screen.queryByText('new-builtin-pattern')).toBeNull());
    });
  }

  it("a row's own Keep mine doesn't close another detector's Compare", async () => {
    const two = det({ ref: 'core/other', id: 2, name: 'Zed', changed: true, outOfDate: true, builtInNow: det({ rules: { 'body-pattern': ['other-pattern'] } }) });
    m.listDetectors.mockResolvedValue(answer([changedAndOutOfDate(), two]));
    let answered!: (v: unknown) => void;
    m.keepChangedDetector.mockReturnValue(new Promise((r) => (answered = r)));
    render(Page);
    await fireEvent.click((await screen.findAllByRole('button', { name: /Keep mine/ }))[0]);
    expect(m.keepChangedDetector).toHaveBeenCalledWith('core/pihole');
    await fireEvent.click(screen.getAllByRole('button', { name: /Compare/ })[1]);
    await screen.findByText('other-pattern');
    answered({ ok: true });
    await waitFor(() => expect(m.listDetectors).toHaveBeenCalledTimes(2));
    expect(screen.queryByText('other-pattern')).not.toBeNull();
  });

  it('a failed Reset from inside Compare shows the error inside the Compare modal', async () => {
    m.listDetectors.mockResolvedValue(stale());
    m.resetDetector.mockRejectedValue(new Error('reset exploded'));
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Compare/ }));
    await screen.findByText('new-builtin-pattern');
    const resets = screen.getAllByRole('button', { name: /Reset to built-in/ });
    await fireEvent.click(resets[resets.length - 1]);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('reset exploded');
    expect(alert.closest('[role="dialog"]')).not.toBeNull();
  });

  it('a bare header pattern is refused in the server\'s words, naming the field as it is on screen', async () => {
    render(Page);
    await fireEvent.click(await screen.findByRole('button', { name: /Add detector/ }));
    await fireEvent.input(await screen.findByLabelText(/^Name/), { target: { value: 'X app' } });
    await fireEvent.input(screen.getByLabelText(/^Ports/), { target: { value: '80' } });
    await fireEvent.input(screen.getByLabelText(/Header patterns/), { target: { value: 'server' } });
    await fireEvent.click(screen.getByRole('button', { name: /Create/ }));
    const msg = await screen.findByText(/^Couldn't save the detector.*a colon, then a pattern/);
    expect(msg.textContent).toBe('Couldn\'t save the detector, nothing was changed: each line in "Header patterns" is a ' +
      'header\'s name, a colon, then a pattern, and "server" isn\'t. To match a header being there at all, use "Response ' +
      'headers present". Change it, then save.');
    expect(m.createDetector).not.toHaveBeenCalled();
  });

  it('a failed load says which list and why, and Retry loads it (review M10)', async () => {
    m.listDetectors.mockReset();
    m.listDetectors.mockRejectedValueOnce(new Error('HOPS hit an error'));
    m.listDetectors.mockResolvedValue(answer([det()]));
    render(Page);
    const chips = () => Array.from(screen.getByRole('group', { name: 'Show' }).querySelectorAll('button')).map((b) => b.textContent?.replace(/\s+/g, ' ').trim());
    expect(chips()).toEqual(['All', 'Built-in', 'Yours']); // no count before the list has been read (A32-8)
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load the detectors: HOPS hit an error.");
    expect(chips()).toEqual(['All', 'Built-in', 'Yours']); // nor when it couldn't be: never "0"
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    expect(await screen.findByText('Pi-hole')).toBeTruthy();
    expect(chips()).toEqual(['All 1', 'Built-in 1', 'Yours 0']);
  });
});

