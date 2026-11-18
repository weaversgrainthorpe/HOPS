<script lang="ts">
  /**
   * THE progress of a long job (UI rulebook 52, same-job audit D15): a styled <progress> with its
   * accessible name and, optionally, its live words ("Scanning … — 40 / 254 addresses"). A discovery
   * scan and Check all links use it.
   */
  interface Props {
    value: number;
    max: number;
    /** The bar's accessible name ("Links checked"). */
    label: string;
    /** Words beside the bar, read out as they change. */
    text?: string;
  }

  let { value, max, label, text }: Props = $props();
</script>

<div class="progress-bar" data-progress-bar>
  <progress max={Math.max(1, max)} value={Math.min(value, Math.max(1, max))} aria-label={label}></progress>
  {#if text}<p class="progress-text" role="status" aria-live="polite">{text}</p>{/if}
</div>

<style>
  .progress-bar {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    min-width: 0;
  }
  progress {
    width: 100%;
    height: 0.5rem;
    border: none;
    border-radius: var(--radius-full);
    background: var(--bg-tertiary);
    accent-color: var(--accent-solid);
    overflow: hidden;
  }
  progress::-webkit-progress-bar {
    background: var(--bg-tertiary);
  }
  progress::-webkit-progress-value {
    background: var(--accent-solid);
    transition: width 0.3s ease;
  }
  progress::-moz-progress-bar {
    background: var(--accent-solid);
  }
  .progress-text {
    margin: 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }
</style>
