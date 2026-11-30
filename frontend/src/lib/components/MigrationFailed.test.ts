import { describe, it, expect, afterEach } from 'vitest';
import { render, screen, cleanup } from '@testing-library/svelte';
import MigrationFailed from './MigrationFailed.svelte';
import { migrationFailure, migrationFailureKind, migrationFailureHint } from '$lib/stores/config';

// The page's advice must fit why the migration failed: never claim a backup that wasn't taken.
describe('MigrationFailed advice', () => {
  afterEach(() => {
    cleanup();
    migrationFailure.set(null);
    migrationFailureKind.set('');
    migrationFailureHint.set('');
  });

  // The start-up upgrade to the new tables (data rework phase 3.1): its own words (what, the safety backup,
  // what to do); the technical words only behind Details, for the admin; no other kind's advice.
  it('a refused or failed upgrade: its own words, the details behind Details', () => {
    const words = 'The upgrade stopped and changed nothing. A copy of your data from before the upgrade is in the backup ' +
      'named "Before the upgrade to 3.2.0" on Settings › Backups. Please report the problem, with the Details';
    migrationFailure.set('row 7: no kind row');
    migrationFailureKind.set('upgrade');
    migrationFailureHint.set(words);
    render(MigrationFailed, { signedIn: true });
    expect(screen.getByText(words)).toBeTruthy();
    const details = screen.getByText('Details').closest('details');
    expect(details?.textContent).toContain('row 7: no kind row');
    expect(screen.queryByText(/2\.2\.1/)).toBeNull();
    expect(screen.queryByText(/github\.com\/weaversgrainthorpe/)).toBeNull();
  });

  it('a refused upgrade, signed out: the words, no details', () => {
    migrationFailure.set("HOPS couldn't start this dashboard data. Sign in to see why.");
    migrationFailureKind.set('upgrade');
    migrationFailureHint.set("This data was last used by a newer HOPS (9.0.0), so this HOPS (3.2.0) didn't change it. Start the newer HOPS again");
    render(MigrationFailed, {});
    expect(screen.getByText(/last used by a newer HOPS/)).toBeTruthy();
    expect(screen.queryByText('Details')).toBeNull();
    expect(screen.getByText('Sign in to see the details.')).toBeTruthy();
  });

  it('a failed conversion: back to 2.2.1 with the pre-v3 backup', () => {
    migrationFailure.set('conversion failed: bad tile');
    migrationFailureKind.set('convert');
    render(MigrationFailed, { signedIn: true });
    expect(screen.getByText(/go back to HOPS 2\.2\.1/)).toBeTruthy();
    // One name (owner, 2026-11-28): the copy is the upgrade backup, named by its words on Settings › Backups.
    expect(screen.getByText(/complete copy of your HOPS 2 data/).textContent).toContain(`Settings › Backups, the one named Before the upgrade to ${__APP_VERSION__}`);
  });

  it('a failed pre-v3 backup: says no copy was saved and nothing was converted', () => {
    migrationFailure.set('pre-migration backup failed: disk full');
    migrationFailureKind.set('backup');
    render(MigrationFailed, { signedIn: true });
    expect(screen.getByText(/could not save a copy of your HOPS 2 data first/)).toBeTruthy();
    expect(screen.queryByText(/complete copy of your HOPS 2 data/)).toBeNull();
    expect(screen.queryByText(/HOPS saved a/)).toBeNull();
  });

  it('pre-release v3 data: no 2.2.1 or backup advice', () => {
    migrationFailure.set('stored config is not in this build\'s layout form');
    migrationFailureKind.set('layout');
    render(MigrationFailed, { signedIn: true });
    expect(screen.getByText(/pre-release build of HOPS 3/)).toBeTruthy();
    expect(screen.queryByText(/go back to HOPS 2\.2\.1/)).toBeNull();
  });

  it('an unreadable stored config: restore a recent backup; no 2.2.1 or pre-v3 advice', () => {
    migrationFailure.set('stored config is not valid JSON: invalid character');
    migrationFailureKind.set('corrupt');
    render(MigrationFailed, { signedIn: true });
    expect(screen.getByText(/Your saved dashboards and settings can't be read\. Restore a recent backup \(Settings › Backups\)/)).toBeTruthy();
    expect(screen.queryByText(/2\.2\.1/)).toBeNull();
    expect(screen.queryByText(/complete copy of your HOPS 2 data/)).toBeNull();
  });

  it('a failed 3.2 layout upgrade: nothing changed, the upgrade backup; no 2.2.1 advice', () => {
    migrationFailure.set('layout upgrade failed: dashboards[1]: tabs is string, want array');
    migrationFailureKind.set('layout-upgrade');
    render(MigrationFailed, { signedIn: true });
    expect(
      screen.getByText(
        `HOPS could not convert your dashboards to the new layout. Nothing was changed; a copy was saved first (Settings › Backups, the one named Before the upgrade to ${__APP_VERSION__}).`
      )
    ).toBeTruthy();
    expect(
      screen.getByText('HOPS 3.1 still opens your data as before, so you can go back to it until this is fixed.')
    ).toBeTruthy();
    expect(screen.getByText(/Please report the problem, with the message above/)).toBeTruthy();
    expect(screen.queryByText(/2\.2\.1/)).toBeNull();
    expect(screen.queryByText(/complete copy of your HOPS 2 data/)).toBeNull();
  });

  it('a failed backup before the 3.2 upgrade: says no copy was saved and nothing was converted', () => {
    migrationFailure.set('pre-upgrade backup failed: disk full');
    migrationFailureKind.set('layout-upgrade-backup');
    render(MigrationFailed, { signedIn: true });
    expect(screen.getByText(/could not save a copy of your data first, so it converted nothing/)).toBeTruthy();
    expect(screen.queryByText(/a copy was saved first/)).toBeNull();
    expect(screen.queryByText(/2\.2\.1/)).toBeNull();
    expect(screen.queryByText(/complete copy of your HOPS 2 data/)).toBeNull();
  });

  // Task 113 fix round 1 (F5): a visitor isn't sent the message, so the words never point at it.
  it('signed out: says to sign in to see the message, never "the message above"', () => {
    migrationFailure.set("HOPS couldn't start this dashboard data. Sign in to see why.");
    migrationFailureKind.set('layout-upgrade-backup');
    const { container } = render(MigrationFailed, {});
    expect(container.textContent).not.toMatch(/message above/);
    expect(container.textContent).toMatch(/Sign in to see the message that says why/);
    expect(container.textContent).toMatch(/Sign in to see the message, then please report/);
  });

  it('signed in: the message above', () => {
    migrationFailure.set('pre-migration backup failed: disk full');
    migrationFailureKind.set('layout-upgrade-backup');
    const { container } = render(MigrationFailed, { signedIn: true });
    expect(container.textContent).toMatch(/Fix the cause in the message above/);
  });
});
