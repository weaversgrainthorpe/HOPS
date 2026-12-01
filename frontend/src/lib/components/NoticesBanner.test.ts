import { describe, it, expect, beforeEach, vi } from 'vitest';

vi.mock('$lib/utils/api', () => ({ dismissNotice: vi.fn(), getConfig: vi.fn() }));
vi.mock('$lib/utils/errors', async (orig) => ({ ...(await orig<typeof import('$lib/utils/errors')>()), logError: vi.fn() }));
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import NoticesBanner from './NoticesBanner.svelte';
import { config, configError, migrationNoticesDismissed, noticesStale, settingsStale } from '$lib/stores/config';
import { dateStyle } from '$lib/utils/dateTime';
import type { Config } from '$lib/types';
import { dismissNotice } from '$lib/utils/api';
import { toast } from '$lib/stores/toast';

const notices = [
  'The tab "Main" on the dashboard "Heimdall Import" (it shared its internal name with something on another dashboard)',
  'The folder "Services" on the dashboard "Heimdall Import" (it shared its internal name with something on another dashboard)'
];

function cfg(migrationNotices?: string[]): Config {
  return { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], migrationNotices };
}

describe('NoticesBanner: rename notices', () => {
  beforeEach(() => {
    migrationNoticesDismissed.set(false);
    config.set(null);
  });

  it('renders nothing without notices', () => {
    config.set(cfg());
    const { container } = render(NoticesBanner);
    expect(container.querySelector('.migration-notices')).toBeNull();
  });

  it('renders nothing for an empty list', () => {
    config.set(cfg([]));
    const { container } = render(NoticesBanner);
    expect(container.querySelector('.migration-notices')).toBeNull();
  });

  it('lists every notice', () => {
    config.set(cfg(notices));
    render(NoticesBanner);
    expect(screen.getByRole('status')).toBeInTheDocument();
    for (const n of notices) {
      expect(screen.getByText(n)).toBeInTheDocument();
    }
  });

  it('dismiss hides the notice for the session and survives a config reload', async () => {
    config.set(cfg(notices));
    const { container } = render(NoticesBanner);
    await fireEvent.click(screen.getByRole('button', { name: /dismiss/i }));
    await tick();
    expect(container.querySelector('.migration-notices')).toBeNull();
    expect(get(migrationNoticesDismissed)).toBe(true);

    config.set(cfg(notices)); // e.g. loadConfig() after a save
    await tick();
    expect(container.querySelector('.migration-notices')).toBeNull();
  });
});

describe('NoticesBanner: server notices', () => {
  const text =
    'Some leftover icons were found and can be tidied up: <b>Home</b>.';
  beforeEach(() => {
    vi.mocked(dismissNotice).mockReset();
    migrationNoticesDismissed.set(false);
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

  it('shows both kinds together; each has its own Dismiss', () => {
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [], migrationNotices: notices, notices: [{ id: 'n', text: 'Hello' }] });
    render(NoticesBanner);
    expect(screen.getByText('Hello')).toBeInTheDocument();
    expect(screen.getByText(notices[0])).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /dismiss/i })).toHaveLength(2);
  });
});

describe('NoticesBanner: never presents doubtful notices as fresh', () => {
  beforeEach(() => {
    noticesStale.set(null);
    migrationNoticesDismissed.set(false);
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
    expect(screen.getByRole('alert').textContent).toMatch(/2 notices from HOPS couldn't be read[\s\S]*see Settings › Logs/i);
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
