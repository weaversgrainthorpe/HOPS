import { describe, it, expect, afterEach } from 'vitest';
import { render, screen, cleanup } from '@testing-library/svelte';
import MigrationFailed from './MigrationFailed.svelte';
import { migrationFailure, migrationFailureKind, migrationFailureHint, migrationFailureReport } from '#lib/stores/config.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';

// The page's advice must fit why the migration failed: never claim a backup that wasn't taken.
describe('MigrationFailed advice', () => {
  afterEach(() => {
    cleanup();
    migrationFailure.set(null);
    migrationFailureKind.set('');
    migrationFailureHint.set('');
    migrationFailureReport.set(false);
  });

  // The start-up upgrade to the new tables (data rework phase 3.1): its own words (what, the safety backup,
  // what to do); no Details (owner, 2026-12-08: "failure technical details should go"; fix round 25): the technical
  // words are in HOPS's log, and the page shows none even if it has some; no other kind's advice.
  it('a refused or failed upgrade: its own words, and no Details', () => {
    const words = 'The upgrade stopped and changed nothing. A copy of your data from before the upgrade is in the backup ' +
      'named "Before the upgrade to 3.2.0" on Settings › Backups. Please report the problem';
    migrationFailure.set('row 7: no kind row');
    migrationFailureKind.set('upgrade');
    migrationFailureHint.set(words);
    const { container } = render(MigrationFailed, { signedIn: true });
    expect(screen.getByText(words)).toBeTruthy();
    // What it does to the admin's things, said once and never the upgrade's own words again (wording round W9).
    expect(screen.getByTestId('effect-line').textContent!.replace(/\s+/g, ' ').trim()).toBe(
      "Until this is put right, your dashboards don't open for anyone: visitors see only that HOPS isn't available.");
    expect(container.textContent).not.toMatch(/Nothing has been changed|couldn't be updated/);
    expect(container.querySelector('details')).toBeNull();
    expect(container.querySelector('pre')).toBeNull();
    expect(container.textContent).not.toContain('row 7: no kind row');
    expect(container.textContent).not.toContain('Details');
    expect(screen.queryByText(/2\.2\.1/)).toBeNull();
    expect(screen.queryByText(/github\.com\/weaversgrainthorpe/)).toBeNull();
  });

  it('a failed upgrade that asks for a report: where, in this tab', () => {
    migrationFailure.set('row 7: no kind row');
    migrationFailureKind.set('upgrade');
    migrationFailureHint.set('The upgrade stopped and changed nothing. Please report the problem');
    migrationFailureReport.set(true);
    const { container } = render(MigrationFailed, { signedIn: true });
    const link = screen.getByRole('link', { name: 'github.com/weaversgrainthorpe/HOPS/issues' });
    expect(link.getAttribute('href')).toBe('https://github.com/weaversgrainthorpe/HOPS/issues');
    expect(container.querySelector('[target]')).toBeNull();
  });

  // R2 "Who is told why" (owner, 2026-11-30): for EVERY kind, anyone not signed in as the admin sees only that
  // HOPS isn't available, and a Sign in; nothing about why.
  for (const kind of ['', 'something-new', 'upgrade', 'unavailable']) {
    it(`signed out (${kind || 'no kind'}): only that HOPS isn't available, and Sign in`, () => {
      migrationFailure.set('');
      migrationFailureKind.set(kind);
      migrationFailureHint.set(kind === 'upgrade' ? 'This data was last used by a newer HOPS' : '');
      const { container } = render(MigrationFailed, {});
      expect(container.textContent?.replace(/\s+/g, ' ').trim()).toBe("HOPS isn't available right now. Sign in");
      expect(screen.getByRole('button', { name: 'Sign in' })).toBeTruthy();
    });
  }

  it('signed out on Settings: only the sentence (the sign-in is on the page)', () => {
    migrationFailure.set('');
    migrationFailureKind.set('unavailable');
    const { container } = render(MigrationFailed, { onSettingsPage: true });
    expect(container.textContent?.trim()).toBe("HOPS isn't available right now.");
  });

  // The server sends the signed-in admin one kind, 'upgrade', with its words. An answer with no words of its own (no
  // kind, or one this page doesn't know) says HOPS stopped, asks for a report with where the log is, and gives no
  // advice of a kind HOPS no longer has (HOPS 2.2.1, a layout, a copy it took).
  for (const kind of ['', 'something-new']) {
    it(`an answer with no words of its own (${kind || 'no kind'}): HOPS stopped, and where to report it`, () => {
      migrationFailure.set('x');
      migrationFailureKind.set(kind);
      const { container } = render(MigrationFailed, { signedIn: true });
      expect(screen.getByText("HOPS didn't send this page what went wrong.")).toBeTruthy();
      expect(screen.getByTestId('report-line').textContent!.replace(/\s+/g, ' ').trim()).toBe(
        "Please report it at github.com/weaversgrainthorpe/HOPS/issues, with HOPS's log: the Installation & Deployment Guide, Logs, says where it is.");
      expect(screen.getByTestId('report-line').textContent).not.toContain('Settings › Logs');
      expect(screen.getByRole('link', { name: 'github.com/weaversgrainthorpe/HOPS/issues' }).getAttribute('target')).toBeNull();
      expect(container.textContent).not.toMatch(/2\.2\.1|3\.1|layout|pre-release|could not save a copy|message above/);
      expect(container.querySelector('pre')).toBeNull();
    });
  }

  // Review R26-7 (R29 4): a failed conversion asks for a report once, in one sentence, with where HOPS's log is; the
  // upgrade's own step ends at "it still opens your data".
  it('a failed conversion: its words, then one request for a report, with where the log is', () => {
    migrationFailure.set('x');
    migrationFailureKind.set('upgrade');
    migrationFailureHint.set('The conversion stopped and changed nothing, so HOPS keeps your data as it was. Start the HOPS you had before again: it still opens your data.');
    migrationFailureReport.set(true);
    const { container } = render(MigrationFailed, { signedIn: true });
    const text = container.textContent!.replace(/\s+/g, ' ');
    expect(text).toContain('The conversion stopped and changed nothing, so HOPS keeps your data as it was. Start the HOPS you had before again: it still opens your data. ' +
      "Please report it at github.com/weaversgrainthorpe/HOPS/issues, with HOPS's log: the Installation & Deployment Guide, Logs, says where it is.");
    expect(text.match(/report/gi)).toHaveLength(1);
  });

  // Review R26-6 (R5): the link to the backups goes to Settings › Backups itself, wherever the page is shown; on that
  // page the line says they are listed below.
  it('the backups line links to Settings › Backups, from the dashboard page and from another Settings page', () => {
    isAuthenticated.set(true); // the dashboard page shows the page with no props: the admin is signed in
    migrationFailure.set('x');
    migrationFailureKind.set('upgrade');
    migrationFailureHint.set('This data was last used by a newer HOPS (9.0.0), so this HOPS (3.2.0) didn\'t change it. Start the newer HOPS again.');
    for (const props of [{}, { signedIn: true, onSettingsPage: true }]) {
      const { container, unmount } = render(MigrationFailed, props);
      const link = screen.getByRole('link', { name: 'Settings › Backups' });
      expect(link.getAttribute('href')).toBe('/settings/backups');
      expect(container.textContent).not.toMatch(/also listed/);
      unmount();
    }
    isAuthenticated.set(false);
  });

  it('on Settings › Backups itself: the backups are listed below, with no link to the page it is on', () => {
    migrationFailure.set('x');
    migrationFailureKind.set('upgrade');
    migrationFailureHint.set('This data was last used by a newer HOPS (9.0.0), so this HOPS (3.2.0) didn\'t change it. Start the newer HOPS again.');
    const { container } = render(MigrationFailed, { signedIn: true, onSettingsPage: true, onBackupsPage: true });
    expect(container.textContent).toContain('Your backups are listed below.');
    expect(screen.queryByRole('link', { name: 'Settings › Backups' })).toBeNull();
  });
});
