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
    background: linear-gradient(
      90deg,
      var(--bg-tertiary) 0%,
      var(--bg-secondary) 50%,
      var(--bg-tertiary) 100%
    );
    background-size: 200% 100%;
    animation: skeleton-pulse 1.5s ease-in-out infinite;
  }

  @keyframes skeleton-pulse {
    0% {
      background-position: 200% 0;
    }
    100% {
      background-position: -200% 0;
    }
  }
</style>
