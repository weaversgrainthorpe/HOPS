<script lang="ts">
  /**
   * A narrow screen (480 px and narrower) shows dashboards only (Task 92): a page that changes things shows
   * this plain panel in its place. The look is the "No dashboards yet" card on "/" (routes/+page.svelte):
   * a picture, the sentence and one primary button.
   */
  import Icon from '@iconify/svelte';
  import Button from './shared/Button.svelte';

  interface Props {
    text: string;
    onBack: () => void;
  }
  let { text, onBack }: Props = $props();
</script>

<div class="needs-bigger-screen" data-testid="needs-bigger-screen">
  <div class="card">
    <Icon icon="mdi:tablet" width="40" />
    <p>{text}</p>
    <div class="actions">
      <Button variant="primary" onclick={onBack}>Back to your dashboard</Button>
    </div>
  </div>
</div>

<style>
  .needs-bigger-screen {
    padding: 2rem 1rem;
  }

  .card {
    max-width: 440px;
    margin: 4rem auto 0;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
  }

  .card :global(svg) {
    color: var(--text-secondary);
  }

  p {
    margin: 0;
    color: var(--text-secondary);
  }

  .actions {
    margin: 0.5rem 0;
  }
</style>
