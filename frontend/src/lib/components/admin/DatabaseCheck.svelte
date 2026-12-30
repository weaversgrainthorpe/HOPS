<script lang="ts">
  import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
  import { CHECK_TRIGGERS, FINDING_KIND, PHYSICAL_STATE } from '#lib/generated/lists.ts';
  /**
   * Check database on Settings › Database (Task 169; its own page since Task 172): the row with the last
   * check and its button, laid out like Settings › Backups' leftover-pictures row, and the result under it:
   *   - no problems: said with the date and time it was checked;
   *   - problems: each one in plain words, with where it is as THE "used by" rows (UsagePlaces: Locate,
   *     and Edit… on a tile);
   *   - damaged: the shared .alert-error, in plain words (SQLite's own report is in HOPS's log: fix round 25);
   *   - couldn't check: said as such, never as "no problems" (backups it couldn't check included, Task 187);
   *   - a damaged backup (Check database's fifth part, Task 187): a warning card naming where it is marked; what else
   *     Settings › Backups lists to look at (a backup with no file, files not in the list, set-aside copies, old files:
   *     Task 4.1): an information card naming it, worth knowing, never a problem with the database;
   * Under the result, always, "What was checked" (Task 178): one line per part (the file, HOPS's tables, the links
   * between records, the saved data, and for Check database the backups) with its own result and counts. While a check runs, THE ProgressBar (as
   * Check all links) says which part it is on, and the last result is not shown as the current one.
   * One check at a time: while one runs the button is busy, and a click that finds one running says so.
   */
  import { onMount } from 'svelte';
  import Icon from '@iconify/svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import UsagePlaces from '#lib/components/shared/UsagePlaces.svelte';
  import ProgressBar from '#lib/components/shared/ProgressBar.svelte';
  import { iconPlace } from '#lib/usage/places.ts';
  import { formatDate, formatDuration, dateStyle } from '#lib/utils/dateTime.ts';
  import { errorReason } from '#lib/utils/errors.ts';
  import { formatCount } from '#lib/utils/formatCount.ts';
  import { RESTORE_BUTTON } from '#lib/utils/backupRetention.ts';
  import { getDatabaseCheck, startDatabaseCheck } from '#lib/utils/api.ts';
  import {
    checkView,
    uncheckedList,
    damagedBackups,
    backupsToLookAt,
    checkKindWords,
    problemsWords,
    runningPartText,
    checkedHeadingWords,
    checkedLines,
    type CheckStatus,
    type LineTone
  } from '#lib/utils/databaseCheck.ts';

  interface Props {
    /** A check finished: the page reads its notices and backups again. */
    onfinished?: () => void;
  }
  let { onfinished }: Props = $props();

  /** How often the page asks whether a running check has finished. */
  const POLL_MS = 1000;

  let status = $state<CheckStatus | null>(null);
  let loadError = $state('');
  let starting = $state(false);
  let startError = $state('');
  /** A click found a check already running: said, and no second one was started. */
  let alreadyRunning = $state(false);
  let timer: ReturnType<typeof setTimeout> | null = null;
  let stopped = false;

  const when = (iso: string) => formatDate(iso, 'dateTime', $dateStyle);
  let running = $derived(status?.running === true);
  /** A check runs, as far as HOPS's last answer says: not said while that answer can't be renewed (loadError). */
  let runningShown = $derived(running && !loadError);
  let last = $derived(status?.last ?? null);
  /** The damage HOPS has on record, whatever the latest check said (review I3). */
  let damaged = $derived(status?.damaged ?? null);
  let view = $derived(last ? checkView(last, damaged ?? undefined) : damaged ? 'damaged' : null);
  let damage = $derived(last?.findings.filter((f) => f.kind === FINDING_KIND.damaged) ?? []);
  let others = $derived(last?.findings.filter((f) => f.kind !== FINDING_KIND.damaged) ?? []);
  let notListed = $derived(last ? Math.max(0, last.count - last.findings.length) : 0);
  let progressText = $derived(running && status ? runningPartText(status) : null);
  // The lines follow the Date and time style (a backup it couldn't check is named by its date, Task 187).
  let lines = $derived(last ? checkedLines(last, $dateStyle) : []);
  /** Each line's icon by its meaning (UI rulebook 58); the words always say the state too. */
  const LINE_ICON: Record<LineTone, string> = {
    ok: 'mdi:check-circle-outline',
    warning: 'mdi:alert-outline',
    damaged: 'mdi:alert-circle-outline'
  };

  onMount(() => {
    void load();
    return () => {
      stopped = true;
      if (timer) clearTimeout(timer);
    };
  });

  /** Read the check's state; while one runs, read it again until it has finished (a missed answer is said, and doesn't stop it). */
  async function load() {
    if (timer) clearTimeout(timer);
    timer = null;
    const wasRunning = running;
    try {
      status = await getDatabaseCheck();
      loadError = '';
    } catch (e) {
      loadError = errorReason(e);
      if (running && !stopped) timer = setTimeout(() => void load(), POLL_MS);
      return;
    }
    if (status.running && !stopped) {
      timer = setTimeout(() => void load(), POLL_MS);
    } else if (wasRunning) {
      alreadyRunning = false;
      onfinished?.();
    }
  }

  async function start() {
    if (running || starting) return;
    starting = true;
    startError = '';
    alreadyRunning = false;
    try {
      const r = await startDatabaseCheck();
      status = r.status;
      alreadyRunning = !r.started;
      if (status.running && !stopped) {
        if (timer) clearTimeout(timer);
        timer = setTimeout(() => void load(), POLL_MS);
      } else {
        onfinished?.();
      }
    } catch (e) {
      startError = `Couldn't start the check: ${errorReason(e)}`;
    } finally {
      starting = false;
    }
  }

  function runningText(s: CheckStatus): string {
    const since = s.runningSince ? ` (since ${when(s.runningSince)})` : '';
    if (s.runningTrigger === CHECK_TRIGGERS.atStart) return `HOPS is checking its database, as it does at every start${since}…`;
    return `Checking the database${since}… The result shows here when it is done; you can leave this page meanwhile.`;
  }
</script>

<div class="db-check" data-testid="database-check">
  <div class="retention check-row">
    <span data-testid="database-check-last">
      {#if runningShown && status}
        {runningText(status)}
      {:else if last}
        Last checked {when(last.checkedAt)} ({checkKindWords(last)}).
      {:else if !loadError}
        HOPS hasn't checked its database since it started.
      {/if}
      {#if status?.lastFullAt}
        <span class="last-full" data-testid="database-check-last-full">Last full check: {when(status.lastFullAt)}.</span>
      {/if}
      HOPS checks its database when it starts and before every backup; Check database also reads every page of the file, and checks every backup.
    </span>
    <Button variant="secondary" icon="mdi:database-check-outline" loading={running || starting} onclick={start}
      >Check database</Button
    >
  </div>

  {#if runningShown && status && progressText}
    <ProgressBar value={(status.runningPart ?? 1) - 1} max={status.runningParts ?? 1} label="Progress of the database check" text={progressText} />
  {/if}

  {#if status?.notRecorded}
    <div class="status-banner boxed check-status" role="alert" data-testid="database-check-not-recorded">
      <Icon icon="mdi:alert-outline" width="18" />
      <span>{status.notRecorded}</span>
    </div>
  {/if}

  {#if alreadyRunning && runningShown}
    <p class="status-banner boxed tone-info check-status" role="status" data-testid="database-check-already">
      <Icon icon="mdi:information-outline" width="18" />
      <span>A check is already running, so no second one was started. Its result shows here when it is done.</span>
    </p>
  {/if}

  {#if startError}
    <div class="alert-error" role="alert" data-testid="database-check-start-error">{startError}</div>
  {/if}

  {#if loadError}
    <LoadError what="the database check" error={loadError} retryLabel="Retry the database check" onretry={load}
      note={running ? 'This page keeps trying by itself, and shows the result here when the check is done.' : undefined} />
  {:else if view && !running}
    {#if view === 'damaged'}
      <div class="alert-error" role="alert" data-testid="database-check-damaged">
        <p>
          HOPS's database is damaged. Restore a recent
          backup: on <a href="/settings/backups">Settings › Backups</a>, click {RESTORE_BUTTON} on the row of one made before {damaged ? when(damaged.since) : 'the damage was found'}.
          Until then HOPS keeps running, makes no new backups and deletes no old ones. Nothing was changed.
          {#if damaged?.byFull && last && last.physical === PHYSICAL_STATE.sound}
            The last check was a quicker one, which can't see this damage; only Check database (the full check) can clear it.
          {/if}
          {#if (last?.skipped?.length ?? 0) > 0}
            Not checked, because the file is damaged: {last?.skipped?.join(' and ')}.
          {/if}
        </p>
      </div>
    {:else if view === 'couldnt' && last}
      <div class="status-banner boxed check-status" role="alert" data-testid="database-check-couldnt">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>
          HOPS couldn't finish checking its database ({when(last.checkedAt)}), so this is not "no problems":
          {uncheckedList(last, $dateStyle).join('; ') || (last.dataChecked ? 'a part of the check didn\'t run' : "HOPS's own data wasn't checked (HOPS was still starting)")}.
          {#if last.physical === PHYSICAL_STATE.unchecked}HOPS still makes its backups, and marks each one on Settings › Backups as made while it couldn't check.{:else}The database file itself was checked and is sound.{/if}
          Click Check database to try again; {IF_IT_KEEPS_HAPPENING}.
        </span>
      </div>
    {:else if view === 'backups' && last}
      {@const n = damagedBackups(last)}
      {@const toLookAt = backupsToLookAt(last)}
      {#if n > 0}
        <div class="status-banner boxed check-status" role="alert" data-testid="database-check-backups-damaged">
          <Icon icon="mdi:alert-outline" width="18" />
          <span>
            HOPS's database is sound, but {n === 1 ? '1 backup is' : `${formatCount(n)} backups are`} damaged and can't be restored
            ({when(last.checkedAt)}). {n === 1 ? 'It is' : 'They are'} marked in the list on <a href="/settings/backups">Settings › Backups</a>:
            delete {n === 1 ? 'it' : 'them'} there. HOPS never deletes a damaged backup by itself.
          </span>
        </div>
      {/if}
      {#if toLookAt}
        <!-- Task 4.1: worth knowing, not a problem with the database: what Settings › Backups lists to look at. -->
        <p class="status-banner boxed tone-info check-status" role="status" data-testid="database-check-backups-files">
          <Icon icon="mdi:information-outline" width="18" />
          <span>
            {#if n === 0}HOPS's database is sound ({when(last.checkedAt)}).{/if}
            <a href="/settings/backups">Settings › Backups</a> lists things for you to look at: {toLookAt}. Each is
            listed there with what to do; HOPS never deletes them by itself.
          </span>
        </p>
      {/if}
    {:else if view === 'ok' && last}
      <p class="status-banner boxed tone-info check-status" role="status" data-testid="database-check-ok">
        <Icon icon="mdi:check-circle-outline" width="18" />
        <span>No problems found ({when(last.checkedAt)}).</span>
      </p>
    {/if}

    {#if last}
      <div class="check-box" data-testid="database-check-checked" data-checked-at={last.checkedAt}>
        <p><strong>What was checked</strong> ({checkedHeadingWords(last, when(last.checkedAt), formatDuration)})</p>
        <ul class="checked">
          {#each lines as l (l.part)}
            <li data-part={l.part} data-part-state={l.state} data-tone={l.tone}>
              <span class="line-icon tone-{l.tone}" aria-hidden="true"><Icon icon={LINE_ICON[l.tone]} width="16" /></span>
              <span>{l.name}: {l.text}</span>
            </li>
          {/each}
        </ul>
      </div>
    {/if}

    {#if last && others.length > 0}
      <div class="check-box check-problems" data-testid="database-check-problems">
        <p>
          <strong>HOPS found {problemsWords(last.count - damage.length)} in your saved data.</strong>
          {#if damage.length === 0 && !damaged}HOPS changed nothing and keeps making backups.{:else}HOPS changed nothing.{/if}
        </p>
        <ul class="findings">
          {#each others as f, i (i)}
            <li data-finding-kind={f.kind}>
              <span class="finding-text">{f.text}</span>
              {#if f.place}
                <UsagePlaces indent={false} places={[iconPlace(f.place, i)]} placesLabel={`Where problem ${i + 1} is`} onplacechanged={load} />
              {/if}
            </li>
          {/each}
        </ul>
        {#if notListed > 0}
          <p class="more">
            {notListed === 1 ? '1 more problem isn\'t' : `${formatCount(notListed)} more problems aren't`} listed. Fix these, then click Check
            database again to see the rest.
          </p>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  /* The row is the page's leftover-pictures row (BackupsPanel .retention.unknown-row); warnings are app.css
     .status-banner and failures .alert-error: only the layout is here. */
  .db-check {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .check-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    margin: 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
    line-height: 1.4;
  }

  .check-row span {
    flex: 1;
    min-width: 12rem;
  }

  .check-status {
    align-items: flex-start;
    margin: 0;
    padding: 0.75rem 1rem;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }

  .alert-error {
    overflow-wrap: anywhere;
  }

  .alert-error p {
    margin: 0;
  }

  /* The problems box; What was checked uses the same box. */
  .check-box {
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-tertiary);
    font-size: var(--font-tiny);
  }

  .check-box p {
    margin: 0 0 0.5rem;
  }

  .checked {
    margin: 0;
    padding: 0;
    list-style: none;
    overflow-wrap: anywhere;
  }

  .checked li {
    display: flex;
    align-items: flex-start;
    gap: 0.4rem;
  }

  .checked li + li {
    margin-top: 0.25rem;
  }

  .line-icon {
    display: inline-flex;
    flex-shrink: 0;
    margin-top: 0.05rem;
  }

  /* Colours by meaning (UI rulebook 2): healthy, a warning, damage. The text tokens, as the .alert-* icons
     take them, so each icon keeps 3:1 or more in every theme (R10). */
  .tone-ok {
    color: var(--color-success-text);
  }

  .tone-warning {
    color: var(--color-warning-text);
  }

  .tone-damaged {
    color: var(--color-error-text);
  }

  /* Every problem counted is in the page, never in a box that scrolls on its own: one below its edge showed no sign
     of being there (fix round 23, the owner's preview: "6 problems" over 5 bullets). The page scrolls. */
  .findings {
    margin: 0;
    padding-left: 1.1rem;
    overflow-wrap: anywhere;
  }

  .findings li + li {
    margin-top: 0.5rem;
  }

  .more {
    color: var(--text-secondary);
  }
</style>
