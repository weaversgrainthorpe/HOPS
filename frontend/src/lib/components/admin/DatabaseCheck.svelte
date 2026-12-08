<script lang="ts">
  import { CHECK_TRIGGERS, FINDING_KIND, PHYSICAL_STATE } from '$lib/generated/lists';
  /**
   * Check database on Settings › Database (Task 169; its own page since Task 172): the row with the last
   * check and its button, laid out like Settings › Backups' leftover-pictures row, and the result under it:
   *   - no problems: said with the date and time it was checked;
   *   - problems: each one in plain words, with where it is as THE "used by" rows (UsagePlaces: Locate,
   *     and Edit… on a tile);
   *   - damaged: the shared .alert-error, with SQLite's own report under "Details";
   *   - couldn't check: said as such, never as "no problems" (backups it couldn't check included, Task 187);
   *   - a damaged backup (Check database's sixth part, Task 187): a warning card naming where it is marked;
   *   - pictures at outside addresses (its fifth part, Task 195): listed with where they are used (THE places
   *     list), and Remove them, which first shows what would go in place, with Cancel (rulebook 32: the
   *     many-at-once delete is Backups' Clean up now pattern), then removes exactly those and lists them on
   *     Settings › Database › Removed pictures;
   * Under the result, always, "What was checked" (Task 178): one line per part (the file, HOPS's tables, the links
   * between records, the saved data) with its own result and counts. While a check runs, THE ProgressBar (as
   * Check all links) says which part it is on, and the last result is not shown as the current one.
   * One check at a time: while one runs the button is busy, and a click that finds one running says so.
   */
  import { onMount } from 'svelte';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import PanelClose from '$lib/components/shared/PanelClose.svelte';
  import { toast } from '$lib/stores/toast';
  import { placesOf, REMOVED_PICTURES_HREF, REMOVED_PICTURES_PLACE } from '$lib/pictures/removedPictures';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import UsagePlaces from '$lib/components/shared/UsagePlaces.svelte';
  import ProgressBar from '$lib/components/shared/ProgressBar.svelte';
  import { iconPlace } from '$lib/usage/places';
  import { formatDate, formatDuration, dateStyle } from '$lib/utils/dateTime';
  import { errorReason } from '$lib/utils/errors';
  import { formatCount } from '$lib/utils/formatCount';
  import { RESTORE_BUTTON } from '$lib/utils/backupRetention';
  import { getDatabaseCheck, startDatabaseCheck, removeOutsidePictures } from '$lib/utils/api';
  import {
    checkView,
    uncheckedList,
    damagedBackups,
    outsidePart,
    outsideFound,
    checkKindWords,
    problemsWords,
    runningPartText,
    checkedHeadingWords,
    checkedLines,
    type CheckStatus,
    type LineTone
  } from '$lib/utils/databaseCheck';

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
  let last = $derived(status?.last ?? null);
  /** The damage HOPS has on record, whatever the latest check said (review I3). */
  let damaged = $derived(status?.damaged ?? null);
  let view = $derived(last ? checkView(last, damaged ?? undefined) : damaged ? 'damaged' : null);
  let damage = $derived(last?.findings.filter((f) => f.kind === FINDING_KIND.damaged) ?? []);
  let others = $derived(last?.findings.filter((f) => f.kind !== FINDING_KIND.damaged) ?? []);
  let notListed = $derived(last ? Math.max(0, last.count - last.findings.length) : 0);
  let progressText = $derived(running && status ? runningPartText(status) : null);
  // Pictures at outside addresses (Task 195): what the check listed, and how many there are in all.
  let outsideRows = $derived(last ? (outsidePart(last)?.outside ?? []) : []);
  let outsideTotal = $derived(last ? outsideFound(last) : 0);
  /** Remove them's panel is open (what would go is shown first, with Cancel). */
  let removing = $state(false);
  let removeBusy = $state(false);
  let removeError = $state('');
  /** What Remove them did, said in place until the next check. */
  let removedNote = $state('');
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

  /** Read the check's state; while one runs, read it again until it has finished. */
  async function load() {
    if (timer) clearTimeout(timer);
    timer = null;
    const wasRunning = running;
    try {
      status = await getDatabaseCheck();
      loadError = '';
    } catch (e) {
      loadError = errorReason(e);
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

  /** Remove them: exactly the pictures listed (by key; HOPS checks each is still there), then check again. */
  async function removeOutside() {
    removeBusy = true;
    removeError = '';
    try {
      const r = await removeOutsidePictures(outsideRows.map((o) => o.key));
      const parts = [`Removed ${r.removed === 1 ? '1 picture' : `${formatCount(r.removed)} pictures`}`];
      if (r.builtIn > 0) parts.push(`${formatCount(r.builtIn)} now use${r.builtIn === 1 ? 's' : ''} the copy of that icon that comes with HOPS`);
      if (r.gone > 0) parts.push(`${formatCount(r.gone)} ${r.gone === 1 ? 'was' : 'were'} no longer there`);
      removedNote = `${parts.join('; ')}. They are listed on ${REMOVED_PICTURES_PLACE}.`;
      toast.success(`Removed ${r.removed === 1 ? '1 picture' : `${formatCount(r.removed)} pictures`}`);
      removing = false;
      await start();
    } catch (e) {
      removeError = `Couldn't remove them: ${errorReason(e)}`;
    } finally {
      removeBusy = false;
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
      {#if running && status}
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

  {#if running && status && progressText}
    <ProgressBar value={(status.runningPart ?? 1) - 1} max={status.runningParts ?? 1} label="Progress of the database check" text={progressText} />
  {/if}

  {#if alreadyRunning && running}
    <p class="status-banner boxed tone-info check-status" role="status" data-testid="database-check-already">
      <Icon icon="mdi:information-outline" width="18" />
      <span>A check is already running, so no second one was started. Its result shows here when it is done.</span>
    </p>
  {/if}

  {#if startError}
    <div class="alert-error" role="alert" data-testid="database-check-start-error">{startError}</div>
  {/if}

  {#if loadError}
    <LoadError what="the database check" error={loadError} retryLabel="Retry the database check" onretry={load} />
  {:else if view && !running}
    {#if view === 'damaged'}
      <div class="alert-error" role="alert" data-testid="database-check-damaged">
        <p>
          HOPS's database is damaged ({damaged?.reason ?? last?.damagedReason ?? 'part of the file can\'t be read'}). Restore a recent
          backup: on <a href="/settings/backups">Settings › Backups</a>, click {RESTORE_BUTTON} on the row of one made before {damaged ? when(damaged.since) : 'the damage was found'}.
          Until then HOPS keeps running, makes no new backups and deletes no old ones. Nothing was changed.
          {#if damaged?.byFull && last && last.physical === PHYSICAL_STATE.sound}
            The last check was a quicker one, which can't see this damage; only Check database (the full check) can clear it.
          {/if}
          {#if (last?.skipped?.length ?? 0) > 0}
            Not checked, because the file is damaged: {last?.skipped?.join(' and ')}.
          {/if}
        </p>
        {#each damage.filter((f) => f.detail) as f, i (i)}
          <details class="problem-details"><summary>Details</summary><pre>{f.detail}</pre></details>
        {/each}
      </div>
    {:else if view === 'couldnt' && last}
      <div class="status-banner boxed check-status" role="alert" data-testid="database-check-couldnt">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>
          HOPS couldn't finish checking its database ({when(last.checkedAt)}), so this is not "no problems":
          {uncheckedList(last, $dateStyle).join('; ') || (last.dataChecked ? 'a part of the check didn\'t run' : "HOPS's own data wasn't checked (HOPS was still starting)")}.
          {#if last.physical === PHYSICAL_STATE.unchecked}HOPS still makes its backups, and marks each one on Settings › Backups as made while it couldn't check.{:else}The database file itself was checked and is sound.{/if}
          Click Check database to try again; if this keeps happening, see Settings › Logs.
        </span>
      </div>
    {:else if view === 'outside' && last}
      <div class="status-banner boxed check-status" role="alert" data-testid="database-check-outside-found">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>
          HOPS's database is sound, but {outsideTotal === 1 ? '1 picture is' : `${formatCount(outsideTotal)} pictures are`} at a web address on another
          site ({when(last.checkedAt)}). {outsideTotal === 1 ? 'It is' : 'They are'} listed below, with Remove them.
        </span>
      </div>
    {:else if view === 'backups' && last}
      {@const n = damagedBackups(last)}
      <div class="status-banner boxed check-status" role="alert" data-testid="database-check-backups-damaged">
        <Icon icon="mdi:alert-outline" width="18" />
        <span>
          HOPS's database is sound, but {n === 1 ? '1 backup is' : `${formatCount(n)} backups are`} damaged and can't be restored
          ({when(last.checkedAt)}). {n === 1 ? 'It is' : 'They are'} marked in the list on <a href="/settings/backups">Settings › Backups</a>:
          delete {n === 1 ? 'it' : 'them'} there. HOPS never deletes a damaged backup by itself.
        </span>
      </div>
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
          <strong>HOPS found {problemsWords(last.count - damage.length)} in its saved data.</strong> Nothing was changed, and
          backups are still made: a backup of slightly wrong data is better than none.
        </p>
        <ul class="findings">
          {#each others as f, i (i)}
            <li data-finding-kind={f.kind}>
              <span class="finding-text">{f.text}</span>
              {#if f.detail}
                <details class="problem-details"><summary>Details</summary><pre>{f.detail}</pre></details>
              {/if}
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

    {#if removedNote}
      <p class="status-banner boxed tone-info check-status" role="status" data-testid="database-check-outside-removed">
        <Icon icon="mdi:check-circle-outline" width="18" />
        <span>{removedNote} <a href={REMOVED_PICTURES_HREF}>Open the list</a>.</span>
      </p>
    {/if}

    {#if last && outsideTotal > 0}
      <div class="check-box" data-testid="database-check-outside">
        <p>
          <strong>{outsideTotal === 1 ? '1 picture is' : `${formatCount(outsideTotal)} pictures are`} at a web address on another site.</strong>
          HOPS only shows its own copy of a picture, so {outsideTotal === 1 ? 'it shows' : 'they show'} HOPS's plain icon, or what's behind
          {outsideTotal === 1 ? 'it' : 'them'} for a background, and a save that keeps {outsideTotal === 1 ? 'it' : 'them'} is refused.
          {outsideTotal === 1 ? 'It was' : 'They were'} put in HOPS's database by hand or by another program: HOPS copies pictures in only when
          older data arrives. Remove them takes {outsideTotal === 1 ? 'it' : 'them'} out of every place below; to use a picture again, copy it in with
          From address on Settings › Icons or Settings › Backgrounds.
        </p>
        <ul class="findings">
          {#each outsideRows as o (o.key)}
            <li data-outside-row>
              <span class="finding-text">{o.picture === 'background' ? 'Background' : 'Icon'}: {o.address}</span>
              {#if placesOf(o).length}
                <UsagePlaces indent={false} places={placesOf(o)} placesLabel={`Where ${o.address} is used`} onplacechanged={load} />
              {/if}
            </li>
          {/each}
        </ul>
        {#if outsideTotal > outsideRows.length}
          <p class="more">
            {formatCount(outsideTotal - outsideRows.length)} more {outsideTotal - outsideRows.length === 1 ? "isn't" : "aren't"} listed. Remove
            these, then click Check database again to see the rest.
          </p>
        {/if}
        {#if removing}
          <div class="cleanup-preview" role="region" aria-label="Remove them preview">
            <PanelClose onclick={() => (removing = false)} />
            <p>
              <strong>{outsideRows.length === 1 ? 'This picture' : `These ${formatCount(outsideRows.length)} pictures`} would be removed from every place
              listed above:</strong>
            </p>
            <ul>
              {#each outsideRows as o (o.key)}<li>{o.address}</li>{/each}
            </ul>
            <p class="why">
              An icon removed shows HOPS's plain icon; a background removed shows what's behind it. HOPS lists them on {REMOVED_PICTURES_PLACE}.
              Nothing is fetched from the other sites.
            </p>
            {#if removeError}<div class="alert-error" role="alert" data-testid="database-check-remove-error">{removeError}</div>{/if}
            <div class="preview-actions">
              <ActionButton action="cancel" onclick={() => (removing = false)} disabled={removeBusy} />
              <ActionButton action="delete" label="Remove them" busy={removeBusy} onclick={() => void removeOutside()} />
            </div>
          </div>
        {:else}
          <div class="preview-actions">
            <Button variant="secondary" onclick={() => { removing = true; removeError = ''; }} disabled={running}>Remove them</Button>
          </div>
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

  /* Remove them's panel: Settings › Backups' Clean up now panel (rulebook 32). */
  /* The panel's look is the shared one in app.css (Backups' Clean up now); here only its place. */
  .cleanup-preview {
    position: relative;
    margin-top: 0.5rem;
  }
</style>
