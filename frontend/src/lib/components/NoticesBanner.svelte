<script lang="ts">
  import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
  import { config, configError, noticesStale, settingsStale, dismissServerNotice } from '#lib/stores/config.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { isBackendOffline } from '#lib/stores/backendStatus.ts';
  import { logError, errorReason } from '#lib/utils/errors.ts';
  import Icon from '@iconify/svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import { downloadNoticeReport } from '#lib/utils/api.ts';
  import { downloadBlob } from '#lib/utils/download.ts';
  import { withLocalTime, withBackupTime, dateStyle } from '#lib/utils/dateTime.ts';
  import { countWords } from '#lib/utils/formatCount.ts';
  import { LINE_GROUPS, LINE_GROUP_HEADINGS } from '#lib/generated/lists.ts';
  import type { NoticeLine } from '#lib/generated/wire.ts';

  // The server's notices (`notices`, e.g. a backup problem): Dismiss is stored on the server (POST), so the notice
  // hides only once that succeeded. (HOPS 2's mixed-up ids, told apart at the upgrade, change nothing a person keeps or
  // shares, so no notice says so: review 3.6c list r4, R4-1; the log keeps the line.)
  let serverNotices = $derived($config?.notices ?? []);
  let unreadable = $derived($config?.noticesUnreadable ?? 0);
  // HOPS's settings couldn't be read at all, so dates show in the default style; this says so (the
  // page's own load error, where it has one, says why: not repeated here).
  // HOPS not answering at all is said once, by the page's outage notice, not here as well.
  let styleNotLoaded = $derived($config === null && $configError !== null && !$isBackendOffline);
  let dismissing = $state<Record<string, boolean>>({});

  // A report's Download (round 29), as the Logs page downloads its text: the same words as the file in the reports
  // folder of HOPS's data folder, named as that file.
  let downloading = $state<Record<string, boolean>>({});
  async function download(id: string) {
    if (downloading[id]) return;
    downloading[id] = true;
    try {
      const { blob, name } = await downloadNoticeReport(id);
      downloadBlob(blob, name);
    } catch (e) {
      logError('Download report', e);
      toast.error(`Couldn't download the report: ${errorReason(e)}`);
    } finally {
      downloading[id] = false;
    }
  }

  // A group's lines under their topics, in the order they come (each topic's lines are together).
  function byTopic(lines: NoticeLine[]): Array<{ topic: string; lines: NoticeLine[] }> {
    const out: Array<{ topic: string; lines: NoticeLine[] }> = [];
    for (const l of lines) {
      const topic = l.topic ?? '';
      const last = out[out.length - 1];
      if (last && last.topic === topic) last.lines.push(l);
      else out.push({ topic, lines: [l] });
    }
    return out;
  }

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

<!-- A line of a notice's list is the reader's sentence alone, with no Details (owner, 2026-12-08: "lets drop the
     technical details - they add no value to admin"); its technical side is in HOPS's log. -->
{#snippet listLine(line: NoticeLine)}
  <li>
    {withLocalTime(withBackupTime(line.text, line.backupAt, line.backupAtText, $dateStyle), line.at, line.atText, 'dateTime', $dateStyle)}
  </li>
{/snippet}

{#each serverNotices as notice (notice.id)}
  <!-- A warning (e.g. a failed backup) is an alert, and so is an error (a damaged database: red); a sticky
       one has no Dismiss: it goes when its cause is fixed. -->
  <div
    class="notice-banner server-notice status-banner boxed lines"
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
        <!-- The notice's list (owner, 2026-12-05: in the notice, behind a fold), the shared details.list, each line
             one sentence. -->
        <details class="list">
          <summary>{notice.report ? 'Show the report' : 'Show the list'}</summary>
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
                  <strong class="line-group-heading">{LINE_GROUP_HEADINGS[group]}</strong>
                  <!-- In each group, a report's lines are gathered by what they are about (owner, 2026-12-23). -->
                  {#each byTopic(inGroup) as t, k (k)}
                    <div class="line-topic">
                      {#if t.topic}<strong class="line-topic-heading">{t.topic}</strong>{/if}
                      <ul>
                        {#each t.lines as line, i (i)}{@render listLine(line)}{/each}
                      </ul>
                    </div>
                  {/each}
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
      {#if notice.report}
        <div class="report-actions">
          <Button variant="secondary" size="small" icon="mdi:download" loading={downloading[notice.id]} onclick={() => download(notice.id)}>Download</Button>
        </div>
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
  <div class="notice-banner unreadable status-banner boxed lines" role="status" data-testid="settings-stale">
    <Icon icon="mdi:alert-outline" width="20" />
    <div class="text">
      Settings changed in another tab may not show here yet: HOPS couldn't be asked for them ({$settingsStale}). Reload the page to update them.
    </div>
  </div>
{/if}

{#if styleNotLoaded}
  <div class="notice-banner unreadable status-banner boxed lines" role="alert" data-testid="date-style-unknown">
    <Icon icon="mdi:alert-outline" width="20" />
    <div class="text">
      HOPS couldn't send its settings to this page, so dates and times show in the standard style (18 Nov 2026, 14:02),
      which may not be the one chosen for this HOPS. Reload the page to try again.
    </div>
  </div>
{/if}

{#if unreadable > 0}
  <div class="notice-banner unreadable status-banner boxed lines" role="alert">
    <Icon icon="mdi:alert-outline" width="20" />
    <div class="text">
      {countWords(unreadable, 'notice')} from HOPS couldn't be read by this page, so
      {unreadable === 1 ? 'it is' : 'they are'} not shown. Reload the page; {IF_IT_KEEPS_HAPPENING}.
    </div>
  </div>
{/if}

<style>
  /* The look is app.css .status-banner (boxed; info, or warning for a problem) and the shared .btn-secondary:
     the theme's colours, never fixed ones. A notice is a card of words and lines (.status-banner.boxed.lines): the
     icon at the top and its lists' indent come from that one rule in app.css, never a copy here (review 3.6c list
     r11, R11-6). */
  .notice-banner {
    margin-bottom: 1rem;
    padding: 0.75rem 1rem;
  }

  .text {
    line-height: 1.4;
    flex: 1;
  }

  ul {
    margin: 0.4rem 0 0;
  }

  /* The list's fold looks like every other (app.css details.list); here only where the fold sits, under the notice's
     words. */
  .list {
    margin-top: 0.4rem;
  }

  /* A report's Download sits under its fold, as the fold sits under the words. */
  .report-actions {
    margin-top: 0.4rem;
  }

  /* Every line in the page, as a list fold's one list is (app.css: Long lists). A group's heading and its spacing
     are app.css's .line-group (shared with the Import dialog); the lines with no group sit as far from the groups
     above them. */
  .line-groups {
    margin-top: 0.4rem;
    overflow-wrap: anywhere;
  }

  .line-groups > * + ul {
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
    overflow-wrap: anywhere; /* the reason in brackets may be one long word: it wraps, never runs off (3.6e) */
  }

  @media (max-width: 480px) {
    .notice-banner {
      padding: 0.6rem 0.75rem;
    }
  }
</style>
