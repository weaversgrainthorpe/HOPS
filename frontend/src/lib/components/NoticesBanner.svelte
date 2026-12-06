<script lang="ts">
  import { config, configError, migrationNoticesDismissed, noticesStale, settingsStale, dismissServerNotice } from '$lib/stores/config';
  import { toast } from '$lib/stores/toast';
  import { isBackendOffline } from '$lib/stores/backendStatus';
  import { logError, errorReason } from '$lib/utils/errors';
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { withLocalTime, withBackupTime, dateStyle } from '$lib/utils/dateTime';
  import { countWords } from '$lib/utils/formatCount';
  import { LINE_GROUPS, type LineGroup } from '$lib/generated/lists';
  import type { NoticeLine } from '$lib/generated/wire';

  // The two small headings of the upgrade's list (owner, 2026-12-05).
  const groupHeadings: Record<LineGroup, string> = { 'look-at': 'You may want to look at', 'nothing-to-do': 'Nothing to do' };

  // Two kinds of notice:
  // - the startup migration's id renames (`migrationNotices`): dismissed for this session only;
  // - the server's one-time notices (`notices`, e.g. a backup problem):
  //   Dismiss is stored on the server (POST), so the notice hides only once that succeeded.
  let renames = $derived($config?.migrationNotices ?? []);
  let serverNotices = $derived($config?.notices ?? []);
  let unreadable = $derived($config?.noticesUnreadable ?? 0);
  // HOPS's settings couldn't be read at all, so dates show in the default style; this says so (the
  // page's own load error, where it has one, says why: not repeated here).
  // HOPS not answering at all is said once, by the page's outage notice, not here as well.
  let styleNotLoaded = $derived($config === null && $configError !== null && !$isBackendOffline);
  let dismissing = $state<Record<string, boolean>>({});

  async function dismiss(id: string) {
    if (dismissing[id]) return;
    dismissing[id] = true;
    try {
      await dismissServerNotice(id);
    } catch (e) {
      logError('Dismiss notice', e);
      toast.error(`Couldn't dismiss the notice: ${errorReason(e)}`);
    } finally {
      dismissing[id] = false;
    }
  }
</script>

{#snippet listLine(line: NoticeLine)}
  <li>
    {withLocalTime(withBackupTime(line.text, line.backupAt, line.backupAtText, $dateStyle), line.at, line.atText, 'dateTime', $dateStyle)}
    {#if line.detail}
      <details class="problem-details"><summary>Details</summary><pre>{line.detail}</pre></details>
    {/if}
  </li>
{/snippet}

{#each serverNotices as notice (notice.id)}
  <!-- A warning (e.g. a failed backup) is an alert, and so is an error (a damaged database: red); a sticky
       one has no Dismiss: it goes when its cause is fixed. -->
  <div
    class="migration-notices server-notice status-banner boxed"
    class:tone-info={notice.level !== 'warning' && notice.level !== 'error'}
    class:tone-error={notice.level === 'error'}
    role={notice.level === 'warning' || notice.level === 'error' ? 'alert' : 'status'}
    data-notice-id={notice.id}
  >
    <Icon icon={notice.level === 'error' ? 'mdi:alert-circle-outline' : notice.level === 'warning' ? 'mdi:alert-outline' : 'mdi:information-outline'} width="20" />
    <!-- Rendered as text: the server's notice text is never markup. -->
    <div class="text">
      <!-- HOPS writes no time in its words, only a mark where the moment goes (atText): the moment is put there in
           the Date and time style; a backup's time (a restore that failed names its backup's) with its seconds, as
           every backup's time is. -->
      {withLocalTime(withBackupTime(notice.text, notice.backupAt, notice.backupAtText, $dateStyle), notice.at, notice.atText, 'dateTime', $dateStyle)}
      <!-- Server data: a link is shown only when its href is a string inside /settings/. -->
      {#if Array.isArray(notice.links) && notice.links.length > 1}
        {#each notice.links.filter((l) => typeof l?.href === 'string' && l.href.startsWith('/settings/')) as l, i (i)}
          <a class="notice-link" href={l.href}>{l.label}</a>
        {/each}
      {:else if typeof notice.link?.href === 'string' && notice.link.href.startsWith('/settings/')}
        <a class="notice-link" href={notice.link.href}>{notice.link.label}</a>
      {/if}
      {#if notice.detail}
        <!-- The technical words, as Settings › Database and › Backups show a problem's (problem-details). -->
        <details class="problem-details"><summary>Details</summary><pre>{notice.detail}</pre></details>
      {/if}
      {#if notice.linesUnreadable}
        <!-- Said outside the fold, so it is seen with the fold closed (review B5). -->
        <span class="unreadable-lines">
          {countWords(notice.linesUnreadable, 'line')} of this notice's list couldn't be read by this page, so
          {notice.linesUnreadable === 1 ? "it isn't" : "they aren't"} shown. Reload the page. If this stays, this page may be from
          another version of HOPS: reload without the saved copy, Ctrl+Shift+R (Cmd+Shift+R on a Mac).
        </span>
      {/if}
      {#if notice.linesGroupUnknown}
        <!-- Said outside the fold, as unreadable lines are (review 3.6c list fixes, M8). -->
        <span class="unreadable-lines">
          This page couldn't tell whether {countWords(notice.linesGroupUnknown, 'line')} of this notice's list
          {notice.linesGroupUnknown === 1 ? 'needs' : 'need'} anything from you, so {notice.linesGroupUnknown === 1 ? 'it is' : 'they are'}
          shown under "You may want to look at". Reload the page. If this stays, this page may be from another version of
          HOPS: reload without the saved copy, Ctrl+Shift+R (Cmd+Shift+R on a Mac).
        </span>
      {/if}
      {#if notice.lines?.length}
        <!-- The notice's list (owner, 2026-12-05: in the notice, behind a fold), as the unknown-fields notice
             shows its list (UnknownFieldsNotice's details.list), each line with its own Details. -->
        <details class="list">
          <summary>Show the list</summary>
          {#if notice.lines.some((l) => l.group)}
            {@const ungrouped = notice.lines.filter((l) => !l.group)}
            <div class="line-groups">
            <!-- The upgrade's list (owner, 2026-12-05): a small heading over each group that has lines, the lines to
                 look at first. The heading is the bold line over a banner's list, as the Discovery scan's warnings
                 show theirs (tenet 12). -->
            {#each LINE_GROUPS as group (group)}
              {@const inGroup = notice.lines.filter((l) => l.group === group)}
              {#if inGroup.length}
                <div class="line-group">
                  <strong class="line-group-heading">{groupHeadings[group]}</strong>
                  <ul>
                    {#each inGroup as line, i (i)}{@render listLine(line)}{/each}
                  </ul>
                </div>
              {/if}
            {/each}
            {#if ungrouped.length}
              <!-- A line with no group at all (a group the page doesn't know goes under "You may want to look at") is still shown, after the groups. -->
              <ul>
                {#each ungrouped as line, i (i)}{@render listLine(line)}{/each}
              </ul>
            {/if}
            </div>
          {:else}
            <ul>
              {#each notice.lines ?? [] as line, i (i)}{@render listLine(line)}{/each}
            </ul>
          {/if}
        </details>
      {/if}
      {#if $noticesStale}
        <em class="stale">This notice may be out of date: it couldn't be refreshed after your last change ({$noticesStale}). Reload the page to update it.</em>
      {/if}
    </div>
    {#if !notice.sticky}
      <ActionButton action="dismiss" small class="dismiss" busy={dismissing[notice.id]} onclick={() => dismiss(notice.id)} />
    {/if}
  </div>
{/each}

{#if $settingsStale}
  <!-- A return re-read failed (AU7): lasting until a read succeeds, whether or not a notice is shown. -->
  <div class="migration-notices unreadable status-banner boxed" role="status" data-testid="settings-stale">
    <Icon icon="mdi:alert-outline" width="20" />
    <div class="text">
      Settings changed in another tab may not show here yet: HOPS couldn't be asked for them ({$settingsStale}). Reload the page to update them.
    </div>
  </div>
{/if}

{#if styleNotLoaded}
  <div class="migration-notices unreadable status-banner boxed" role="alert" data-testid="date-style-unknown">
    <Icon icon="mdi:alert-outline" width="20" />
    <div class="text">
      HOPS couldn't send its settings to this page, so dates and times show in the standard style (18 Nov 2026, 14:02),
      which may not be the one chosen for this HOPS. Reload the page to try again.
    </div>
  </div>
{/if}

{#if unreadable > 0}
  <div class="migration-notices unreadable status-banner boxed" role="alert">
    <Icon icon="mdi:alert-outline" width="20" />
    <div class="text">
      {countWords(unreadable, 'notice')} from HOPS couldn't be read by this page, so
      {unreadable === 1 ? 'it is' : 'they are'} not shown. Reload the page; if this stays, see Settings › Logs.
    </div>
  </div>
{/if}

<!-- The startup migration renamed duplicate ids. Nothing was lost, but links or
     bookmarks to the old ids may need updating, so say exactly what changed (by name: the server
     words each line, never with an id). -->
{#if renames.length > 0 && !$migrationNoticesDismissed}
  <div class="migration-notices status-banner boxed tone-info" role="status">
    <Icon icon="mdi:information-outline" width="20" />
    <div class="text">
      <strong>When HOPS updated your saved dashboards, a few tiles, folders or tabs were given new internal names.</strong>
      Nothing was removed. Links or bookmarks to these may need updating:
      <ul>
        {#each renames as notice (notice)}
          <li>{notice}</li>
        {/each}
      </ul>
    </div>
    <ActionButton action="dismiss" small class="dismiss" onclick={() => migrationNoticesDismissed.set(true)} />
  </div>
{/if}

<style>
  /* The look is app.css .status-banner (boxed; info, or warning for a problem) and the shared .btn-secondary:
     the theme's colours, never fixed ones. */
  .migration-notices {
    align-items: flex-start;
    margin-bottom: 1rem;
    padding: 0.75rem 1rem;
  }

  .text {
    line-height: 1.4;
    flex: 1;
  }

  ul {
    margin: 0.4rem 0 0;
    padding-left: 1.2rem;
    word-break: break-word;
  }

  /* The list's fold and Details look like every other (app.css details.list, .problem-details); here only where
     the fold sits, under the notice's words. */
  .list {
    margin-top: 0.4rem;
  }

  /* The groups scroll as one, as a list fold's one list does (app.css details.list ul): one scroll area, not one
     per group. Each group's heading sits a little apart from the group above it. */
  .line-groups {
    margin-top: 0.4rem;
    max-height: 12rem;
    overflow-y: auto;
    overflow-wrap: anywhere;
  }

  .line-groups ul {
    margin-top: 0.2rem;
    max-height: none;
    overflow-y: visible;
  }

  .line-groups > * + * {
    margin-top: 0.5rem;
  }

  .notice-link {
    font-weight: 600;
    white-space: nowrap;
  }

  .unreadable-lines {
    display: block;
    margin-top: 0.3rem;
  }

  .stale {
    display: block;
    margin-top: 0.3rem;
    color: var(--color-warning-text);
  }

  @media (max-width: 480px) {
    .migration-notices {
      padding: 0.6rem 0.75rem;
    }
  }
</style>
