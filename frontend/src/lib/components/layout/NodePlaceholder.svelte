<script lang="ts">
  import { isAuthenticated } from '#lib/stores/auth.ts';

  // A tile or folder whose saved data can't be drawn. It is named by its name (never its id: the
  // id goes to the console only, with the technical reason). Why, and what to do, are for the signed-in admin
  // alone (owner, 2026-11-30, R2 "Who is told why"; as ParkedDraftBanner and MigrationFailed decide it): a
  // signed-out visitor sees only that it can't be shown.
  interface Props {
    id: string;
    /** The tile's or folder's name, when it has one. */
    name?: string;
    reason: string;
    style?: string;
  }
  let { id, name = '', reason, style = '' }: Props = $props();

  $effect(() => {
    console.error(`HOPS layout: can't display node "${id}": ${reason}`);
  });

  let what = $derived(name.trim() ? `"${name.trim()}"` : 'This tile or folder');
</script>

<div class="node-placeholder" role="alert" data-node-id={id} {style}>
  <strong>{what} can't be shown</strong>
  {#if $isAuthenticated}
    <span class="reason">Its saved position or contents are damaged. To delete it, click the pencil in the top bar, right-click it and choose Delete; or restore an earlier backup in Settings (the gear) › Backups.</span>
  {/if}
</div>

<style>
  .node-placeholder {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    padding: 0.5rem;
    overflow: hidden;
    border: 2px dashed var(--color-error);
    border-radius: 0.5rem;
    color: var(--color-error-text);
    font-size: var(--font-tiny);
    overflow-wrap: anywhere;
  }
  .reason { opacity: 0.8; }
</style>
