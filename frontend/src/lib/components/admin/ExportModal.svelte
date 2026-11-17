<script lang="ts">
  // Export from edit mode (the navbar's Export dashboards button): every dashboard, or any one. It
  // exports what is SAVED: with unsaved changes in the edit session it says so, and offers Save. The
  // export itself is the one Settings › Dashboards uses (exportDashboards).
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import { dashboards } from '$lib/stores/config';
  import { dirty, save as saveDraft } from '$lib/stores/editSession';
  import { exportDashboards, type ExportTarget } from '$lib/utils/exportDashboards';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();
  let exporting = $state(false);
  let exportingId = $state<string | null>(null);
  /** The last export's failure, with its reason (also toasted). */
  let failure = $state<string | null>(null);
  let saving = $state(false);
  // Every dashboard the server exports, in display order.
  const allDashboards = $derived($dashboards);

  async function run(target: ExportTarget) {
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
    if (saving) return;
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
  maxWidth="550px"
>
  <p class="description">Save dashboards to a file that Import can read back. Each export holds the dashboards with their tabs, folders and tiles, and the pictures they use. Settings, the theme and the icons library are not included: they are in <a href="/settings/backups">Settings › Backups</a>.</p>

  {#if $dirty}
    <div class="unsaved-note" role="status" data-testid="export-unsaved">
      <Icon icon="mdi:alert" width="20" />
      <p>Your unsaved changes aren't in the export. Save first to include them.</p>
      <ActionButton action="save" small busy={saving} onclick={saveFirst} />
    </div>
  {/if}

  {#if failure}
    <div class="error-box" role="alert" data-testid="export-error">{failure}</div>
  {/if}

  <div class="export-section">
    <h3>Export all</h3>
    <p class="section-description">Saves every dashboard in one file. It is not a backup of the app.</p>
    <button class="btn-primary" onclick={() => run('all')} disabled={exporting}>
      {#if exporting}
        <Icon icon="mdi:loading" width="20" class="spin" />
        Exporting…
      {:else}
        <Icon icon="mdi:export" width="20" />
        Export all ({allDashboards.length} dashboards)
      {/if}
    </button>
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
            <button
              class="btn-secondary btn-sm"
              onclick={() => run({ id: dashboard.id, name: dashboard.name })}
              disabled={exportingId === dashboard.id}
              aria-label={`Export ${dashboard.name}`}
            >
              {#if exportingId === dashboard.id}
                <Icon icon="mdi:loading" width="18" class="spin" />
              {:else}
                <Icon icon="mdi:export" width="18" />
              {/if}
              Export
            </button>
          </div>
        {/each}
      </div>
    </div>
  {/if}

  <div class="info-box">
    <Icon icon="mdi:information-outline" width="20" />
    <div>
      <p><strong>Tip:</strong> A single dashboard can be imported into any HOPS. It is added alongside the dashboards already there, with its address changed if another dashboard already uses it.</p>
    </div>
  </div>

  {#snippet footer()}
    <ActionButton action="close" onclick={onClose} />
  {/snippet}
</Modal>

<style>
  .description {
    margin: 0 0 1.5rem 0;
    font-size: 0.875rem;
    color: var(--text-secondary);
    line-height: 1.5;
  }

  .unsaved-note {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
    border: 1px solid var(--color-warning, #f59e0b);
    border-radius: 0.5rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
  }
  .unsaved-note p {
    flex: 1;
    margin: 0;
    font-size: 0.875rem;
  }
  .error-box {
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
    border-radius: 0.5rem;
    border: 1px solid var(--color-error);
    color: var(--color-error-text, #b91c1c);
    background: var(--bg-secondary);
    font-size: 0.875rem;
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
    font-size: 0.8125rem;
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
    font-size: 0.875rem;
  }

  .dashboard-path {
    font-size: 0.75rem;
    color: var(--accent-text);
    font-family: monospace;
  }

  .info-box {
    display: flex;
    gap: 0.75rem;
    padding: 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    margin-top: 0.5rem;
  }

  .info-box p {
    margin: 0;
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }

  /* .btn-primary, .btn-secondary, .btn-sm styles are defined globally in app.css */
  /* .spin animation is defined globally in app.css */
</style>
