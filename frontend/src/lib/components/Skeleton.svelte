<script lang="ts">
  /**
   * Skeleton loading component for placeholder content
   * Displays animated pulse effect while content is loading
   */

  interface Props {
    /** Width of the skeleton (CSS value) */
    width: string;
    /** Height of the skeleton (CSS value) */
    height: string;
    /** Border radius (CSS value) */
    radius?: string;
  }

  let { width, height, radius = '0.25rem' }: Props = $props();
</script>

<div class="skeleton" style:width style:height style:border-radius={radius}></div>

<style>
  .skeleton {
    background: var(--bg-tertiary);
    animation: skeleton-pulse 1.5s ease-in-out infinite;
  }

  @keyframes skeleton-pulse {
    50% { opacity: 0.5; }
  }
</style>
