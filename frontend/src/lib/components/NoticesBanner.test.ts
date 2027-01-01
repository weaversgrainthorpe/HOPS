import { describe, it, expect, beforeEach, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

vi.mock('#lib/utils/api.ts', () => ({ dismissNotice: vi.fn(), getConfig: vi.fn(), downloadNoticeReport: vi.fn() }));
vi.mock('#lib/utils/download.ts', async (orig) => ({ ...(await orig<typeof import('#lib/utils/download.ts')>()), downloadBlob: vi.fn() }));
vi.mock('#lib/utils/errors.ts', async (orig) => ({ ...(await orig<typeof import('#lib/utils/errors.ts')>()), logError: vi.fn() }));
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import NoticesBanner from './NoticesBanner.svelte';
import { config, configError, noticesStale, settingsStale } from '#lib/stores/config.ts';
import { dateStyle, formatDate, backupTime, setHopsTimeZone, UNKNOWN_TIME } from '#lib/utils/dateTime.ts';
import type { Config } from '#lib/types/index.ts';
import { dismissNotice, downloadNoticeReport } from '#lib/utils/api.ts';
import { isDatabaseDamaged } from '#lib/utils/errors.ts';
import { downloadBlob } from '#lib/utils/download.ts';
import { toast } from '#lib/stores/toast.ts';

const notices = [
  'The tab "Main" on the dashboard "Heimdall Import" (it shared its internal name with something on another dashboard)',
  'The folder "Services" on the dashboard "Heimdall Import" (it shared its internal name with something on another dashboard)'
];

function cfg(): Config {
  return { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] };
}

// Review 3.6c list r4, R4-1 (controller ruling; R29 rule 1, a message about nothing of the reader's is not shown):
// HOPS 2's mixed-up ids, told apart at the upgrade, change nothing a person keeps or shares, so no banner says so; an
// answer from an older server that still holds such a list shows nothing.
describe('NoticesBanner: ids HOPS 2 had mixed up', () => {
  beforeEach(() => {
    config.set(null);
  });

  it('shows nothing about internal names, even when an answer holds the old list', () => {
    config.set({ ...cfg(), migrationNotices: notices } as unknown as Config);
    const { container } = render(NoticesBanner);
    expect(container.textContent ?? '').not.toMatch(/internal name/i);
    expect(screen.queryByRole('button', { name: /dismiss/i })).toBeNull();
  });
});

describe('NoticesBanner: server notices', () => {
  const text =
    'Some leftover icons were found and can be tidied up: <b>Home</b>.';
  beforeEach(() => {
    vi.mocked(dismissNotice).mockReset();
    noticesStale.set(null);
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], notices: [{ id: 'example-notice', text }] });
  });

  it('shows the notice text as text (never markup)', () => {
    const { container } = render(NoticesBanner);
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(container.querySelector('b')).toBeNull();
  });

  it('Dismiss calls the API and hides the notice once it succeeded', async () => {
    let done!: () => void;
    vi.mocked(dismissNotice).mockReturnValue(new Promise<void>((r) => (done = r)));
    render(NoticesBanner);
    await fireEvent.click(screen.getByRole('button', { name: /dismiss/i }));
    expect(dismissNotice).toHaveBeenCalledWith('example-notice');
    expect(screen.getByText(text)).toBeInTheDocument(); // not hidden before the server agreed
    done();
    await new Promise((r) => setTimeout(r, 0));
    await tick();
    expect(screen.queryByText(text)).toBeNull();
    expect(get(config)?.notices ?? []).toEqual([]);
  });

  it('a failed dismiss toasts and the notice stays', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.mocked(dismissNotice).mockRejectedValue(new Error('HOPS hit an error'));
    render(NoticesBanner);
    await fireEvent.click(screen.getByRole('button', { name: /dismiss/i }));
    await new Promise((r) => setTimeout(r, 0));
    await tick();
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/couldn't dismiss/i));
    expect(screen.getByText(text)).toBeInTheDocument();
  });

});

describe('NoticesBanner: never presents doubtful notices as fresh', () => {
  beforeEach(() => {
    noticesStale.set(null);
  });

  it('marks the notices "may be out of date" when the last re-read failed', () => {
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], notices: [{ id: 'n', text: 'Hello' }] });
    noticesStale.set('HOPS hit an error');
    render(NoticesBanner);
    expect(screen.getByText(/may be out of date/i)).toBeInTheDocument();
  });

  it('says when notices from the server could not be read', () => {
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], notices: [], noticesUnreadable: 2 });
    render(NoticesBanner);
    expect(screen.getByRole('alert').textContent).toMatch(/2 notices from HOPS couldn't be read[\s\S]*Reload the page; if it keeps happening, please report it in About HOPS[\s\S]*with what Settings › Logs shows/i);
  });
});

describe('NoticesBanner: sticky warnings (backup problems)', () => {
  beforeEach(() => {
    config.set(null);
  });

  it('shows a backup problem as an alert with no Dismiss, next to an ordinary notice that has one', () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [],
      notices: [
        { id: 'backup-backup-failed-1', text: 'The automatic backup taken when HOPS started failed at 25 Oct 2026 10:00:00 UTC: disk full.', level: 'warning', sticky: true },
        { id: 'example-notice', text: 'Something changed that is worth a look.' }
      ]
    });
    render(NoticesBanner);
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('when HOPS started failed at 25 Oct 2026 10:00:00 UTC: disk full.');
    expect(alert.querySelector('button')).toBeNull();
    expect(screen.getAllByRole('button', { name: 'Dismiss' })).toHaveLength(1);
  });
});

describe('NoticesBanner: notice link', () => {
  const base = { id: 'example-notice', text: 'Something changed that is worth a look.' };

  // Task 195: a notice that tells of removed pictures links to the list, as the store sends it.
  it('an import that removed pictures links to Settings › Database › Removed pictures', () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [],
      notices: [{
        id: 'stored-4', kind: 'import-pictures-removed', level: 'warning', picturesRemoved: true,
        text: 'Some pictures couldn\'t be kept when "hops-export.json" was imported. See which, and where they were used, on Settings › Database › Removed pictures.',
        link: { href: '/settings/database/removed-pictures', label: 'Settings › Database › Removed pictures' }
      }]
    });
    render(NoticesBanner);
    expect(screen.getByRole('link', { name: 'Settings › Database › Removed pictures' })).toHaveAttribute('href', '/settings/database/removed-pictures');
  });

  it('renders the link after the text', () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [],
      notices: [{ ...base, link: { href: '/settings/dashboards/dead-links', label: 'Review dead links' } }]
    });
    render(NoticesBanner);
    const a = screen.getByRole('link', { name: 'Review dead links' });
    expect(a).toHaveAttribute('href', '/settings/dashboards/dead-links');
  });

  it('renders several links (the one notice about pictures copied in: both Settings pages), none outside /settings/', () => {
    const links = [
      { href: '/settings/backgrounds', label: 'Settings › Backgrounds' },
      { href: '/settings/icons', label: 'Settings › Icons' },
      { href: 'https://evil.example/', label: 'Click me' }
    ];
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], notices: [{ ...base, link: links[0], links }] });
    render(NoticesBanner);
    expect(screen.getByRole('link', { name: 'Settings › Backgrounds' })).toHaveAttribute('href', '/settings/backgrounds');
    expect(screen.getByRole('link', { name: 'Settings › Icons' })).toHaveAttribute('href', '/settings/icons');
    expect(screen.queryByRole('link', { name: 'Click me' })).toBeNull();
  });

  it('does not render a link whose href is outside /settings/', () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [],
      notices: [
        { ...base, link: { href: 'https://evil.example/', label: 'Click me' } },
        { id: 'other', text: 'Other', link: { href: 'javascript:alert(1)', label: 'Run' } }
      ]
    });
    render(NoticesBanner);
    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.getByText(base.text)).toBeInTheDocument();
  });

  it('renders the notice with no link when the href is not a string', () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [],
      notices: [{ ...base, link: { href: 42, label: 'Number' } as unknown as { href: string; label: string } }]
    });
    render(NoticesBanner);
    expect(screen.getByText(base.text)).toBeInTheDocument();
    expect(screen.queryByRole('link')).toBeNull();
  });

  it('renders no link when the notice has none', () => {
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], notices: [base] });
    render(NoticesBanner);
    expect(screen.queryByRole('link')).toBeNull();
  });
});

describe('NoticesBanner: times, links and the Date and time style', () => {
  beforeEach(() => {
    config.set(null);
    configError.set(null);
    dateStyle.set('named');
  });

  it('shows a server moment in this browser\'s time and style, and the notice\'s settings link', () => {
    const at = '2026-11-18T14:02:00Z';
    const d = new Date(at);
    const hhmm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], notices: [
        { id: 'status-save-failed', text: "HOPS couldn't save status check results (since 99:99: locked).", level: 'warning', sticky: true, at, atText: '99:99' },
        { id: 'status-checks-behind', text: 'Checks are behind.', level: 'warning', sticky: true, link: { href: '/settings/global#status-checks', label: 'Status check settings' } }
      ]
    });
    const { container } = render(NoticesBanner);
    expect(container.textContent).toContain(`(since ${d.getDate()} Nov 2026, ${hhmm}: locked)`);
    expect(container.textContent).not.toContain('99:99');
    const a = screen.getByRole('link', { name: 'Status check settings' });
    expect(a.getAttribute('href')).toBe('/settings/global#status-checks');
  });

  it('says so when the settings could not be read at all, without repeating the error or pointing at Settings', () => {
    configError.set('HOPS answered with an error');
    render(NoticesBanner);
    const t = screen.getByTestId('date-style-unknown').textContent ?? '';
    expect(t).toContain("HOPS couldn't send its settings to this page, so dates and times show in the standard style (18 Nov 2026, 14:02)");
    expect(t).not.toContain('HOPS answered with an error');
    expect(t).not.toContain('Settings');
  });

  // Task 9.59 (3): reading again doesn't help a damaged database; the page's own error says what does.
  it('never says to reload when the database is damaged', () => {
    configError.set("HOPS's database is damaged. Restore a recent backup.");
    render(NoticesBanner);
    const t = screen.getByTestId('date-style-unknown').textContent ?? '';
    expect(t).toContain('which may not be the one chosen for this HOPS.');
    expect(t).not.toContain('Reload');
    expect(t).not.toContain('damaged');
  });

  // The browser knows it by its first sentence (isDatabaseDamaged), so the server's own words are read here, not a copy.
  it("knows the server's own words for a damaged database", () => {
    const go = readFileSync(resolve(process.cwd(), '../backend/internal/api/backup_notices.go'), 'utf8');
    const words = /^const damagedReadText = "([^"]+)"/m.exec(go)?.[1];
    expect(words, 'damagedReadText in backup_notices.go').toBeTruthy();
    expect(isDatabaseDamaged(words!)).toBe(true);
  });

  it('says nothing about the style when it was read', () => {
    config.set({ format: 0, configRevision: '', signedOutButtons: true, timeZone: 'UTC', dashboards: [], dateStyle: 'us' });
    render(NoticesBanner);
    expect(screen.queryByTestId('date-style-unknown')).toBeNull();
  });
});

describe('settings that may be out of date after a failed return re-read (AU7)', () => {
  it('a lasting line, with no notice on screen, until a read succeeds', async () => {
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] } as unknown as Config);
    settingsStale.set('HOPS is not answering');
    render(NoticesBanner);
    const line = screen.getByTestId('settings-stale');
    expect(line.textContent).toContain("Settings changed in another tab may not show here yet: HOPS couldn't be asked for them (HOPS is not answering). Reload the page to update them.");
    settingsStale.set(null);
    await tick();
    expect(screen.queryByTestId('settings-stale')).toBeNull();
  });
});

// Phase 3.6c (owner, 2026-12-05): a notice's list is in the notice, behind "Show the list"; each line is the reader's
// sentence alone, with no Details (owner, 2026-12-08: "lets drop the technical details - they add no value to admin");
// the notice has no Details either (owner, 2026-12-08: "failure technical details should go"; fix round 25); a line
// this page can't read is said.
describe('NoticesBanner: a notice with a list', () => {
  beforeEach(() => {
    dateStyle.set('named');
  });

  it('shows the list in a fold, each line one sentence with no Details, and the notice has no Details', async () => {
    config.set({
      ...cfg(),
      notices: [{
        id: 'stored-7', text: 'HOPS 3.2.0 changed how it stores your data. Here is everything that changed, and anything it couldn\'t keep.',
        // An answer that still carries technical words (an older HOPS sent them): the page never shows them.
        ...({ detail: 'notice detail words' } as object),
        lines: [{ text: 'Largest background was at its old default (50 MB), so it now follows HOPS\'s default, 25 MB.' },
          { text: 'A picture was removed.' }],
        linesUnreadable: 1
      }]
    });
    const { container } = render(NoticesBanner);
    const fold = container.querySelector('details.list')!;
    expect(fold.querySelector('summary')!.textContent).toBe('Show the list');
    const items = fold.querySelectorAll(':scope > ul > li');
    expect(items).toHaveLength(2);
    expect(items[0].textContent).toContain("Largest background was at its old default (50 MB), so it now follows HOPS's default, 25 MB.");
    expect(items[0].querySelector('details')).toBeNull();
    expect(items[1].querySelector('details')).toBeNull();
    expect(items[1].textContent!.trim()).toBe('A picture was removed.');
    expect(fold.textContent).not.toContain('Details');
    expect(fold.textContent).not.toContain('example.com');
    // A line this page couldn't read is said outside the fold, so it is seen with the fold closed (review B5).
    const unread = container.querySelector('.server-notice .text > .unreadable-lines')!;
    expect(unread.textContent!.replace(/\s+/g, ' ').trim()).toBe(
      "1 line of this notice's list couldn't be read by this page, so it isn't shown. Reload the page.");
    expect(container.querySelector('.server-notice details.problem-details')).toBeNull();
    expect(container.querySelector('.server-notice pre')).toBeNull();
    expect(container.querySelector('.server-notice')!.textContent).not.toContain('Details');
    expect(container.querySelector('.server-notice')!.textContent).not.toContain('notice detail words');
    // Dismissible (a stored notice).
    expect(screen.getByRole('button', { name: /dismiss/i })).toBeInTheDocument();
  });

  it('counts unreadable lines in the one number style (review B6)', () => {
    config.set({ ...cfg(), notices: [{ id: 'stored-9', text: 'Changed.', lines: [{ text: 'One.' }], linesUnreadable: 1234 }] });
    const { container } = render(NoticesBanner);
    expect(container.querySelector('.unreadable-lines')!.textContent!.replace(/\s+/g, ' ')).toContain("1,234 lines of this notice's list couldn't be read by this page, so they aren't shown.");
  });

  it('counts notices it couldn\'t read in the one number style', () => {
    config.set({ ...cfg(), notices: [], noticesUnreadable: 1234 });
    const { container } = render(NoticesBanner);
    expect(container.querySelector('.notice-banner.unreadable[role="alert"]')!.textContent!.replace(/\s+/g, ' '))
      .toContain("1,234 notices from HOPS couldn't be read by this page, so they are not shown.");
  });

  // Tenet 13 on a line (review B3): the moment shows in the HOPS time zone and the chosen style, never the server's
  // words; a moment this page can't read says so.
  it('shows a moment a line names in the HOPS time zone and the Date and time style; one it can\'t read says so', () => {
    setHopsTimeZone('America/New_York');
    dateStyle.set('us');
    try {
      const at = '2026-12-06T10:00:00Z';
      const atText = '6 Dec 2026 10:00:00 UTC';
      config.set({
        ...cfg(),
        notices: [{ id: 'stored-8', text: 'HOPS changed how it stores your data.',
          lines: [{ text: `Backups: the first automatic clean-up of your backups waits until ${atText}.`, at, atText },
            { text: `Something happened (${atText}).`, at: 'not a moment', atText }] }]
      });
      const { container } = render(NoticesBanner);
      const items = container.querySelectorAll('details.list li');
      const shown = formatDate(at, 'dateTime', 'us');
      expect(shown).toContain('5:00'); // 10:00 UTC is 05:00 in New York, in the US style
      expect(items[0].textContent!.trim()).toBe(`Backups: the first automatic clean-up of your backups waits until ${shown}.`);
      expect(items[1].textContent!.trim()).toBe(`Something happened (${UNKNOWN_TIME}).`);
      expect(container.textContent).not.toContain(atText);
    } finally {
      setHopsTimeZone('UTC');
    }
  });

  // A restore that failed names when it was raised and when its backup was made: the backup's time with its seconds,
  // as every backup's time is shown (review S4, B1).
  it('shows a failed restore\'s backup time with its seconds, and when the notice was raised', () => {
    const at = '2026-12-05T09:00:01Z';
    const backupAt = '2026-12-04T08:00:02Z';
    config.set({ ...cfg(), notices: [{ id: 'stored-3', level: 'warning',
      text: "Couldn't restore the backup from 4 Dec 2026 08:00:02 UTC when HOPS restarted (5 Dec 2026 09:00:01 UTC): it failed.",
      at, atText: '5 Dec 2026 09:00:01 UTC', backupAt, backupAtText: '4 Dec 2026 08:00:02 UTC' }] });
    const { container } = render(NoticesBanner);
    expect(container.querySelector('.server-notice .text')!.textContent).toContain(
      `Couldn't restore the backup from ${backupTime(backupAt, 'named')} when HOPS restarted (${formatDate(at, 'dateTime', 'named')}): it failed.`);
    expect(container.textContent).not.toContain('UTC');
  });

  // Review R1 (round 3): HOPS writes no time in a notice's words, only a mark where the moment goes; the page puts
  // each moment there through the one formatter, once (a backup's with its seconds), and never shows the mark.
  it('puts each moment where the words mark it, in the Date and time style, and never shows the mark', () => {
    const at = '2026-12-05T09:00:01Z';
    const backupAt = '2026-12-04T08:00:02Z';
    config.set({ ...cfg(), notices: [{ id: 'stored-4', level: 'warning',
      text: "Couldn't restore the backup from {backup made} when HOPS restarted ({when}): it failed.",
      at, atText: '{when}', backupAt, backupAtText: '{backup made}',
      lines: [{ text: 'Backups: the first automatic clean-up of your backups waits until {when}.', at, atText: '{when}' }] }] });
    const { container } = render(NoticesBanner);
    const text = container.querySelector('.server-notice .text')!.textContent!;
    expect(text).toContain(
      `Couldn't restore the backup from ${backupTime(backupAt, 'named')} when HOPS restarted (${formatDate(at, 'dateTime', 'named')}): it failed.`);
    expect(container.querySelector('details.list li')!.textContent!.trim()).toBe(
      `Backups: the first automatic clean-up of your backups waits until ${formatDate(at, 'dateTime', 'named')}.`);
    expect(text.split(formatDate(at, 'dateTime', 'named')).length - 1).toBe(2); // once in the words, once in the line
    expect(text).not.toMatch(/\{when\}|\{backup made\}/);
  });

  // Owner, 2026-12-23: "reported elements should be grouped by type: Dashboard. Backups, Tidy-up, etc".
  it('gathers a report\'s lines under what they are about, inside each group', () => {
    config.set({ ...cfg(), notices: [{ id: 'stored-8', text: 'HOPS upgraded your data.', report: true, lines: [
      { text: 'Your scans were cleared.', group: 'look-at', topic: 'Discovery' },
      { text: 'HOPS keeps 10.', group: 'nothing-to-do', topic: 'Backups' },
      { text: 'The first clean-up waits.', group: 'nothing-to-do', topic: 'Backups' },
      { text: '30 settings were removed.', group: 'nothing-to-do', topic: 'Tidy-up' }] }] });
    const { container } = render(NoticesBanner);
    const groups = [...container.querySelectorAll('.line-group')].map((g) => [...g.querySelectorAll('.line-topic')].map((t) => [
      t.querySelector('.line-topic-heading')!.textContent, ...[...t.querySelectorAll('li')].map((li) => li.textContent!.trim())]));
    expect(groups).toEqual([
      [['Discovery', 'Your scans were cleared.']],
      [['Backups', 'HOPS keeps 10.', 'The first clean-up waits.'], ['Tidy-up', '30 settings were removed.']]]);
  });

  // Owner, 2026-12-06 ("ok to both"): inside Show the list, a small heading "You may want to look at" above the lines
  // to look at and "Nothing to do" above the rest, each only when its group has lines; a list with no groups (a
  // restore's) has no headings.
  it('puts the upgrade\'s lines under their two small headings, each only when its group has lines', () => {
    const lines = [
      { text: 'Look one.', group: 'look-at' as const }, { text: 'Look two.', group: 'look-at' as const },
      { text: 'Fine one.', group: 'nothing-to-do' as const }];
    config.set({ ...cfg(), notices: [{ id: 'stored-5', text: 'HOPS changed how it stores your data.', lines }] });
    const { container, unmount } = render(NoticesBanner);
    const fold = container.querySelector('details.list')!;
    const groups = [...fold.querySelectorAll('.line-group')].map((g) => ({
      heading: g.querySelector('.line-group-heading')!.textContent!.trim(),
      lines: [...g.querySelectorAll('li')].map((li) => li.textContent!.trim())
    }));
    expect(groups).toEqual([
      { heading: 'You may want to look at', lines: ['Look one.', 'Look two.'] },
      { heading: 'Nothing to do', lines: ['Fine one.'] }]);
    unmount();

    config.set({ ...cfg(), notices: [{ id: 'stored-6', text: 'HOPS changed how it stores your data.',
      lines: [{ text: 'Fine one.', group: 'nothing-to-do' as const }] }] });
    const only = render(NoticesBanner);
    expect([...only.container.querySelectorAll('.line-group-heading')].map((h) => h.textContent!.trim())).toEqual(['Nothing to do']);
    only.unmount();

    config.set({ ...cfg(), notices: [{ id: 'stored-7', text: 'The restore kept these.', lines: [{ text: 'One.' }, { text: 'Two.' }] }] });
    const plain = render(NoticesBanner);
    expect(plain.container.querySelector('.line-group-heading')).toBeNull();
    expect([...plain.container.querySelectorAll('details.list li')].map((li) => li.textContent!.trim())).toEqual(['One.', 'Two.']);
  });

  // HOPS always says a report's line's group (notices_tables.go). One that came without is still shown, with the lines to
  // look at (the safe side: it may ask something of the reader).
  it('a line with no group, in a list that has groups, is shown under "You may want to look at"', () => {
    config.set({ ...cfg(), notices: [{ id: 'stored-9', text: 'HOPS changed how it stores your data.',
      lines: [{ text: 'Known.', group: 'look-at' as const }, { text: 'Fine.', group: 'nothing-to-do' as const },
        { text: 'No group.' }] }] });
    const { container } = render(NoticesBanner);
    expect([...container.querySelectorAll('.line-group')].map((g) => [...g.querySelectorAll('.line-group-heading, li')].map((x) => x.textContent!.trim())))
      .toEqual([['You may want to look at', 'Known.', 'No group.'], ['Nothing to do', 'Fine.']]);
    expect(container.querySelectorAll('details.list li')).toHaveLength(3);
    expect(container.querySelector('.unreadable-lines')).toBeNull();
  });

  // Review L16: a line about one backup names it by its time, with its seconds, as Settings › Backups shows it.
  it('puts a backup\'s time where a line marks it, with its seconds', () => {
    const backupAt = '2026-12-04T08:00:02Z';
    config.set({ ...cfg(), notices: [{ id: 'stored-8', text: 'HOPS changed how it stores your data.',
      lines: [{ text: "Backups: your backup from {backup made} couldn't be read.", group: 'look-at' as const, backupAt, backupAtText: '{backup made}' }] }] });
    const { container } = render(NoticesBanner);
    expect(container.querySelector('details.list li')!.textContent!.trim()).toBe(
      `Backups: your backup from ${backupTime(backupAt, 'named')} couldn't be read.`);
  });

  it('has no fold for a notice with no list', () => {
    config.set({ ...cfg(), notices: [{ id: 'x', text: 'A plain notice.' }] });
    const { container } = render(NoticesBanner);
    expect(container.querySelector('details.list')).toBeNull();
    expect(container.querySelector('details.problem-details')).toBeNull();
  });
});

// Review 3.6c list r7, R7-6: a group's heading has one look, shared in app.css (tenet 12), used by this banner and the
// Import dialog's result boxes; neither component draws its own.
describe('the group heading look', () => {
  const read = (path: string) => readFileSync(fileURLToPath(new URL(path, import.meta.url)), 'utf8');
  it('is in app.css, and not in either component', () => {
    const app = read('../../app.css');
    expect(app).toMatch(/\.line-group-heading\s*\{[^}]*font-weight/);
    expect(app).toMatch(/\.line-group > \.line-group-heading \+ ul\s*\{[^}]*margin/);
    for (const file of ['./NoticesBanner.svelte', './admin/ImportModal.svelte']) {
      const style = (read(file).match(/<style[\s\S]*<\/style>/)?.[0] ?? '').replace(/\/\*[\s\S]*?\*\//g, '');
      expect(style, file).not.toMatch(/\.line-group(-heading)?\b(?!s)/);
    }
  });
});


// Round 29 (owner, 2026-12-08, "One report, not many banners"): an upgrade's or a restore's one notice holds its report
// behind "Show the report", in the two groups, with Download (the Logs page's way: the text as a file).
describe('NoticesBanner: a report', () => {
  beforeEach(() => {
    vi.mocked(downloadNoticeReport).mockReset();
    vi.mocked(downloadBlob).mockReset();
    noticesStale.set(null);
  });

  const reportFile = 'hops-upgrade-report-2026-12-08-175302.txt';
  const report = {
    id: 'stored-3', report: true,
    text: 'HOPS upgraded your data to 3.2.0: 1 thing to look at. The same report is in the file "hops-upgrade-report-2026-12-08-175302.txt", in the reports folder of HOPS\'s data folder.',
    lines: [{ text: 'Look.', group: 'look-at' as const }, { text: 'Fine.', group: 'nothing-to-do' as const }]
  };

  it('shows the report behind "Show the report", in its groups, with Download', async () => {
    const blob = new Blob(['the report']);
    vi.mocked(downloadNoticeReport).mockResolvedValue({ blob, name: reportFile });
    config.set({ ...cfg(), notices: [report] });
    const { container } = render(NoticesBanner);
    const fold = container.querySelector('details.list')!;
    expect(fold.querySelector('summary')!.textContent).toBe('Show the report');
    expect([...fold.querySelectorAll('.line-group-heading')].map((h) => h.textContent!.trim())).toEqual(['You may want to look at', 'Nothing to do']);
    await fireEvent.click(screen.getByRole('button', { name: 'Download' }));
    await new Promise((r) => setTimeout(r, 0));
    expect(downloadNoticeReport).toHaveBeenCalledWith('stored-3');
    expect(downloadBlob).toHaveBeenCalledWith(blob, reportFile);
    // Dismissible, as every stored notice is.
    expect(screen.getByRole('button', { name: /dismiss/i })).toBeInTheDocument();
  });

  it('a report with nothing to do has no fold, and still its Download', () => {
    config.set({ ...cfg(), notices: [{ ...report, text: 'HOPS restored a backup: nothing for you to do.', lines: undefined }] });
    const { container } = render(NoticesBanner);
    expect(container.querySelector('details.list')).toBeNull();
    expect(screen.getByRole('button', { name: 'Download' })).toBeInTheDocument();
  });

  it('a download that fails says so, and the report stays', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.mocked(downloadNoticeReport).mockRejectedValue(new Error('HOPS hit an error'));
    config.set({ ...cfg(), notices: [report] });
    render(NoticesBanner);
    await fireEvent.click(screen.getByRole('button', { name: 'Download' }));
    await new Promise((r) => setTimeout(r, 0));
    await tick();
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Couldn't download the report: /));
    expect(downloadBlob).not.toHaveBeenCalled();
  });

  it('a notice that is not a report keeps "Show the list" and has no Download', () => {
    config.set({ ...cfg(), notices: [{ id: 'stored-4', text: 'The restore kept these.', lines: [{ text: 'One.' }] }] });
    const { container } = render(NoticesBanner);
    expect(container.querySelector('details.list summary')!.textContent).toBe('Show the list');
    expect(screen.queryByRole('button', { name: 'Download' })).toBeNull();
  });
});
