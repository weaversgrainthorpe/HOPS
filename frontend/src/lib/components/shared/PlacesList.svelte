<script lang="ts" module>
  import type { ShowTarget } from '#lib/utils/showIt.ts';
  /** One place that uses something: its path, and (when it can be shown) where Locate goes. */
  export interface Place {
    key: string;
    label: string;
    locate?: ShowTarget;
    /** Locate's own action, for a place showOnDashboard can't target (a dashboard itself). */
    open?: () => void;
  }
</script>

<script lang="ts">
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  /**
   * THE list of places that use something about to be removed (an icon in use, a helper computer's
   * remote script tiles): one line per place, with the one Locate button where the place can be shown.
   */
  import { showOnDashboard } from '#lib/utils/showIt.ts';

  /** After Locate has revealed a place (the dialog holding the list closes then, as Search's Locate does). */
  let { places, label, onlocate }: { places: Place[]; label: string; onlocate?: () => void } = $props();

  function locate(place: Place) {
    if (place.open) place.open();
    else if (place.locate) showOnDashboard(place.locate);
    onlocate?.();
  }
</script>

<ul class="places" aria-label={label}>
  {#each places as p (p.key)}
    <!-- No white space around the label: a place's text is exactly its label. -->
    <li data-place={p.key}><span class="where">{p.label}</span>{#if p.open || p.locate}{@const place = p}<ActionButton
          action="locate" class="locate"
          onclick={() => locate(place)} />{/if}</li>
  {/each}
</ul>

<style>
  .places {
    margin: 0;
    padding-left: 1.2rem; /* every place in the page or the dialog's body (app.css: Long lists) */
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }
  li {
    padding: 0.15rem 0;
  }
  li:has(:global(.locate)) {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }
  .where {
    min-width: 0;
  }
  li :global(.locate) {
    flex: 0 0 auto;
  }
</style>
