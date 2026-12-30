<script lang="ts">
  // Export from edit mode (the navbar's Export dashboards button): every dashboard, or any one. It
  // exports what is SAVED: with unsaved changes in the edit session it says so, and offers Save. The
  // export itself is the one Settings › Dashboards uses (exportDashboards).
  import Icon from '@iconify/svelte';
  import { countWords } from '#lib/utils/formatCount.ts';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import { dashboards } from '#lib/stores/config.ts';
  import { dirty, save as saveDraft } from '#lib/stores/editSession.ts';
  import { exportDashboards, type ExportTarget } from '#lib/utils/exportDashboards.ts';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();
  let exporting = $state(false);
  let exportingId = $state<string | null>(null);
  /** The last export's failure, with its reason (also toasted). */
  let failure = $state<string | null>(null);
  let saving = $state(false);
  /** An export or the Save is on its way: the dialog can't be closed (closing wouldn't stop it, as Edit dashboard), and
   *  no other export or Save starts. */
  const busy = $derived(exporting || exportingId !== null || saving);
  // Every dashboard the server exports, in display order.
  const allDashboards = $derived($dashboards);

  async function run(target: ExportTarget) {
    if (busy) return;
    failure = null;
    if (target === 'all') exporting = true;
    else exportingId = target.id;
    try {
      failure = await exportDashboards(target);
      if (!failure && target === 'all') onClose();
    } finally {
      exporting = false;
      exportingId = null;
    }
  }

  /** Save the edit session's draft here, so the export includes it (the save says how it went). */
  async function saveFirst() {
    if (busy) return;
    saving = true;
    try {
      await saveDraft();
    } finally {
      saving = false;
    }
  }
</script>

<Modal
  id="export-config"
  title="Export dashboards"
  titleIcon="mdi:export"
  onClose={onClose}
  onBeforeClose={() => !busy}
  size="medium"
>
  <p class="description">Save dashboards to a file that Import can read back. Each export holds the dashboards with their tabs, folders and tiles, and the icons and backgrounds they use. Settings and the icons library are not included: they are in Settings › Backups. The theme is in neither: each browser keeps its own.</p>

  {#if $dirty}
    <div class="alert-warning unsaved-note" role="status" data-testid="export-unsaved">
      <Icon icon="mdi:alert-outline" width="20" />
      <p>Your unsaved changes aren't in the export. Save first to include them.</p>
      <ActionButton action="save" small busy={saving} disabled={busy} onclick={saveFirst} />
    </div>
  {/if}

  {#if failure}
    <div class="alert-error error-box" role="alert" data-testid="export-error">{failure}</div>
  {/if}

  <div class="export-section">
    <h3>Export all</h3>
    <p class="section-description">Saves every dashboard in one file. It is not a backup of the app.</p>
    <Button icon="mdi:export" loading={exporting} disabled={busy} onclick={() => run('all')}>{exporting ? 'Exporting…' : `Export all (${countWords(allDashboards.length, 'dashboard')})`}</Button>
  </div>

  {#if allDashboards.length > 0}
    <div class="export-section">
      <h3>Export one dashboard</h3>
      <p class="section-description">Saves a single dashboard. It can be imported into another HOPS and is added alongside the dashboards already there.</p>
      <div class="dashboard-list">
        {#each allDashboards as dashboard (dashboard.id)}
          <div class="dashboard-item">
            <div class="dashboard-info">
              <span class="dashboard-name">{dashboard.name}</span>
              <span class="dashboard-path">{dashboard.path}</span>
            </div>
            <ActionButton
              action="export"
              small
              ariaLabel={`Export ${dashboard.name}`}
              busy={exportingId === dashboard.id}
              disabled={busy}
              onclick={() => run({ id: dashboard.id, name: dashboard.name })}
            />
          </div>
        {/each}
      </div>
    </div>
  {/if}

  <div class="info-box tip">
    <Icon icon="mdi:information-outline" width="20" />
    <div>
      <p><strong>Tip:</strong> A single dashboard can be imported into any HOPS. It is added alongside the dashboards already there, with its address changed if another dashboard already uses it.</p>
    </div>
  </div>

</Modal>

<style>
  .description {
    margin: 0 0 1.5rem 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
    line-height: 1.5;
  }

  /* The looks are app.css .alert-warning and .alert-error (consistency audit 3 CA3-12); these only
     lay them out. */
  .unsaved-note {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin-bottom: 1rem;
  }
  .unsaved-note p {
    flex: 1;
    margin: 0;
  }
  .error-box {
    margin-bottom: 1rem;
  }

  .export-section {
    padding: 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    margin-bottom: 1rem;
  }

  .export-section h3 {
    margin: 0 0 0.5rem 0;
    font-size: 1rem;
    color: var(--text-primary);
  }

  .section-description {
    margin: 0 0 1rem 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  .dashboard-list {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .dashboard-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.75rem;
    background: var(--bg-tertiary);
    border-radius: 0.375rem;
  }

  .dashboard-info {
    display: flex;
    flex-direction: column;
    gap: 0.125rem;
    min-width: 0;
  }

  .dashboard-name {
    font-weight: 500;
    color: var(--text-primary);
    font-size: var(--font-small);
  }

  .dashboard-path {
    font-size: var(--font-tiny);
    color: var(--accent-text);
    font-family: var(--font-mono);
  }


  /* .btn-primary, .btn-secondary, .btn-sm styles are defined globally in app.css */
  /* .spin animation is defined globally in app.css */
  /* The tip is app.css .info-box. */
  .tip {
    margin-top: 0.5rem;
  }
</style>
