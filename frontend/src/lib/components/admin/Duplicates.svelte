<script lang="ts">
  import Button from '#lib/components/shared/Button.svelte';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import { named } from '#lib/utils/untitled.ts';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  // Settings › Dashboards: tiles that point at the same address (imports, Discovery or copies),
  // with a merge that keeps one and deletes the others. A merge is a normal layout edit: one
  // revision-checked save per dashboard, never silent (a preview and a confirmation first), and
  // refused visibly when a dashboard is being edited or has changed elsewhere.
  import { onMount } from 'svelte';
  import { config } from '#lib/stores/config.ts';
  import { drawnIcon, entryLists } from '#lib/icons/iconPointer.ts';
  import { iconUrlSummary } from '#lib/icons/iconManage.ts';
  import { saveReportChanges, safetyNetText, SAFETY_NET_LINK, reportPath, type ReportTile } from '#lib/editor/reportActions.ts';
  import ReportRow from '#lib/components/shared/ReportRow.svelte';
  import { findDuplicates, removeTiles, scopeGroups, DUP_SCOPES, type DupScope, type ScopedGroup as DupGroup, type DupTile } from '#lib/utils/duplicates.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { DEFAULT_OPEN_MODE, OPEN_MODE_WORDS } from '#lib/utils/openModeWords.ts';
  import type { OpenMode } from '#lib/generated/lists.ts';

  // The heading and "Finding duplicates…" paint first; the search (seconds over ~100,000 tiles)
  // runs after, so the page never sits blank and unresponsive with no sign of work.
  let started = $state(false);
  onMount(() => {
    const raf = requestAnimationFrame(() => setTimeout(() => (started = true), 0));
    return () => cancelAnimationFrame(raf);
  });
  const report = $derived(started ? findDuplicates($config) : null);

  // A page of groups at a time: drawing thousands at once froze the browser (and queued every
  // click made meanwhile, silently).
  const PAGE = 50;
  let limit = $state(PAGE);

  const SCOPE_KEY = 'hops.duplicates.scope';
  function loadScope(): DupScope {
    try {
      const v = localStorage.getItem(SCOPE_KEY);
      if (DUP_SCOPES.some((x) => x.id === v)) return v as DupScope;
    } catch {
      /* nsf: allow With storage unavailable the default is used, which is fine for a viewer convenience. */
    }
    return 'all';
  }
  let scope = $state<DupScope>(loadScope());
  const scopeInfo = $derived(DUP_SCOPES.find((x) => x.id === scope)!);
  const shown = $derived(report ? scopeGroups(report.groups, scope) : []);
  const visible = $derived(shown.slice(0, limit));
  function setScope(s: DupScope) {
    scope = s;
    limit = PAGE;
    merging = null;
    refusal = '';
    try {
      localStorage.setItem(SCOPE_KEY, s);
    } catch {
      /* nsf: allow The choice isn't remembered, but it still works for this visit. */
    }
  }
  /** group address -> id of the tile to keep. */
  let keep = $state<Record<string, string>>({});
  /** The group whose merge preview is open. */
  let merging = $state<string | null>(null);
  let busy = $state(false);
  let refusal = $state('');

  const tileCount = (n: number) => countWords(n, 'tile');
  const tilePath = (t: DupTile) => reportPath([...t.path, t.name]);

  /** The tile dialog's words for how it opens. */
  const opensHow = (t: DupTile) => OPEN_MODE_WORDS[(t.openMode || DEFAULT_OPEN_MODE) as OpenMode] ?? OPEN_MODE_WORDS[DEFAULT_OPEN_MODE];

  /** Its icon in the tile dialog's words (TileIconField); one of an icon set by its name in the icon lists. */
  function iconWords(t: DupTile): string {
    const lists = entryLists(undefined, $config);
    const drawn = drawnIcon(t.icon, lists);
    if (drawn.none) return 'No icon';
    if (drawn.missing) return 'Icon missing';
    if (drawn.address) return iconUrlSummary(drawn.address, lists.map((l) => l?.find((e) => e.ref === t.icon)).find(Boolean)?.name);
    return drawn.name ? `Built-in icon: ${drawn.name.slice(drawn.name.indexOf(':') + 1)}` : 'Default icon';
  }

  /** What differs between the copies, so the user can choose which to keep. */
  function differences(g: DupGroup, t: DupTile): string[] {
    const out: string[] = [];
    if (g.tiles.some((o) => o.name !== t.name)) out.push(`name "${t.name || '(none)'}"`);
    if (g.tiles.some((o) => o.icon !== t.icon)) out.push(iconWords(t));
    if (g.tiles.some((o) => opensHow(o) !== opensHow(t))) out.push(`opens: ${opensHow(t)}`);
    if (g.tiles.some((o) => o.awayUrl !== t.awayUrl)) out.push(`away address ${t.awayUrl || '(none)'}`);
    if (g.tiles.some((o) => o.url !== t.url)) out.push(`written ${t.url}`);
    return out;
  }

  // A kept tile deleted (or edited out of the group) from its row: the first one is kept instead.
  const keeperOf = (g: DupGroup): string => {
    const k = keep[g.key];
    return k && g.tiles.some((t) => t.id === k) ? k : g.tiles[0].id;
  };
  const doomed = (g: DupGroup) => g.tiles.filter((t) => t.id !== keeperOf(g));

  function startMerge(g: DupGroup) {
    refusal = '';
    merging = g.key;
  }
  function cancelMerge() {
    merging = null;
    refusal = '';
  }

  async function confirmMerge(g: DupGroup) {
    if (busy) return;
    refusal = '';
    const gone = doomed(g);
    const byDash = new Map<string, DupTile[]>();
    for (const t of gone) byDash.set(t.dashboardId, [...(byDash.get(t.dashboardId) ?? []), t]);
    busy = true;
    try {
      // THE report save (reportActions): refused while a dashboard is being edited, revision-checked,
      // one save per dashboard. Row Delete uses the same.
      const r = await saveReportChanges(
        [...byDash].map(([dashboardId, tiles]) => ({
          dashboardId,
          dashboardName: tiles[0].dashboardName,
          change: (d) => removeTiles(d, new Set(tiles.map((t) => t.id)))
        })),
        { refused: 'Not merged', then: 'merge', conflictUndone: 'nothing more was deleted', failed: "Couldn't merge" }
      );
      if (!r.ok) {
        refusal = r.wayBack ? `${r.message} ${r.wayBack}` : r.message;
        return;
      }
      toast.success(`Merged: kept "${tilePath(g.tiles.find((t) => t.id === keeperOf(g))!)}" and deleted ${tileCount(gone.length)}. ${r.wayBack}`);
      merging = null;
    } finally {
      busy = false;
    }
  }

  /** A row's Edit… or Delete: the list is worked out from the dashboards, so it follows by itself; only a merge preview of a changed group closes. */
  function rowChanged(g: DupGroup) {
    if (merging === g.key) cancelMerge();
  }

  const reportTile = (t: DupTile): ReportTile => ({
    id: t.id, name: t.name, dashboardId: t.dashboardId, dashboardPath: t.dashboardPath,
    dashboardName: t.dashboardName, tabId: t.tabId, folderIds: t.folderIds
  });
</script>

<section class="dupes" aria-labelledby="duplicates-title" data-testid="duplicates">
  <h2 id="duplicates-title" class="section-title">Duplicates</h2>
  <p class="lede">
    Tiles that point at the same address, on any dashboard, tab or folder. Addresses are compared ignoring capitals
    in the site's name, a default port and a trailing slash; <code>www.</code> counts as a different address.
  </p>
  {#if !$config}
    <p class="muted">Loading…</p>
  {:else}
    <!-- A short fixed filter: the one chip look (app.css .filter-toggles, Task 54 / audit L2). -->
    <div class="scope" role="group" aria-label="Show duplicates">
      <span class="muted">Show</span>
      <div class="filter-toggles">
        {#each DUP_SCOPES as o (o.id)}
          <button type="button" aria-pressed={scope === o.id} disabled={busy} onclick={() => setScope(o.id)} data-dup-scope={o.id}>{o.label}</button>
        {/each}
      </div>
    </div>
    {#if !report}
      <p class="muted" role="status" aria-busy="true" data-state="working">Finding duplicates…</p>
    {:else if shown.length === 0}
      <EmptyState data-state="none" text={scope === 'all' ? `No duplicate addresses across ${tileCount(report.totalTiles)}.` : `No duplicates ${scopeInfo.within}.`} />
    {:else}
      <p class="muted" role="status" data-dup-count>{countWords(shown.length, 'group')} {scopeInfo.within}</p>
      {#each visible as g (g.key)}
        <div class="report-group" data-dup-group={g.address}>
          <div class="addr"><code>{g.address}</code> <span class="muted">{tileCount(g.tiles.length)}</span></div>
          <ul class="report-rows">
            {#each g.tiles as t (t.id)}
              {@const diffs = differences(g, t)}
              <ReportRow
                name={t.name}
                path={reportPath(t.path)}
                tile={reportTile(t)}
                address={t.url}
                onchanged={() => rowChanged(g)}
                labelled
                data-dup-tile={t.id}
              >
                {#snippet lead()}
                  <input
                    type="radio"
                    name={`keep-${g.key}`}
                    value={t.id}
                    checked={keeperOf(g) === t.id}
                    disabled={busy}
                    onchange={() => { keep[g.key] = t.id; if (merging === g.key) refusal = ''; }}
                  />
                {/snippet}
                {#if diffs.length}<span class="detail">{diffs.join(' · ')}</span>{/if}
                {#if t.awayUrl && !diffs.some((x) => x.startsWith('away'))}<span class="detail">away address {t.awayUrl}</span>{/if}
              </ReportRow>
            {/each}
          </ul>
          {#if merging === g.key}
            <div class="preview" role="group" aria-label="Merge preview" data-merge-preview>
              <p>
                <strong>Keeps</strong> "{tilePath(g.tiles.find((t) => t.id === keeperOf(g))!)}".<br />
                <strong data-merge-deletes>Deletes {tileCount(doomed(g).length)}: {doomed(g).map((t) => `"${t.path[0]} › ${named(t.name)}"`).join(', ')}</strong>
              </p>
              <p class="muted" data-safety-net>{safetyNetText()} <a href={SAFETY_NET_LINK.href}>{SAFETY_NET_LINK.text}</a></p>
              <div class="btns">
                <ActionButton action="cancel" disabled={busy} onclick={cancelMerge} />
                <ActionButton action="delete" label={busy ? 'Merging…' : `Delete ${tileCount(doomed(g).length)}`} disabled={busy} onclick={() => confirmMerge(g)} />
              </div>
            </div>
          {:else}
            <div class="btns">
              <Button variant="secondary" disabled={busy} onclick={() => startMerge(g)}>Merge, keeping the selected tile…</Button>
            </div>
          {/if}
          {#if refusal && merging === g.key}<p class="error" role="alert" data-merge-refusal>{refusal}</p>{/if}
        </div>
      {/each}
      {#if shown.length > visible.length}
        <p class="more" data-dup-more>
          <Button variant="secondary" onclick={() => (limit += PAGE)}>Show {formatCount(Math.min(PAGE, shown.length - visible.length))} more ({formatCount(shown.length - visible.length)} not shown yet)</Button>
        </p>
      {/if}
    {/if}
  {/if}
</section>

<style>
  p { margin: 0.4rem 0; line-height: 1.45; }
  .muted { color: var(--text-secondary); font-size: var(--font-small); }
  .error { color: var(--color-error-text); }
  .scope { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem; margin: 0.6rem 0; }
  .addr code { overflow-wrap: anywhere; }
  .preview { margin-top: 0.5rem; padding: 0.6rem 0.8rem; border: 1px solid var(--color-error); border-radius: 0.4rem; }
  .more { display: flex; flex-wrap: wrap; align-items: center; gap: 0.75rem; }
  .btns { display: flex; gap: 0.5rem; flex-wrap: wrap; margin-top: 0.4rem; }
</style>
