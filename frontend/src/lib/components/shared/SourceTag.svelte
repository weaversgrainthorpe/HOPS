<script lang="ts">
  /**
   * THE small tag on a picture: where it comes from ("Material Design", "From an address") or how it
   * works ("Offline", "Online only", "Chosen"). One look wherever a picture is listed or chosen:
   * Settings › Icons, Settings › Backgrounds and both pickers (UsageGroup's tags are these), and the
   * background picker's chosen pictures.
   */
  let { text }: { text: string } = $props();
</script>

<span class="source-tag" data-source-tag>{text}</span>

<style>
  .source-tag {
    display: inline-block;
    font-size: var(--font-tiny);
    padding: 0 0.35rem;
    border: 1px solid var(--border);
    border-radius: 9999px;
    color: var(--text-secondary);
    background: var(--bg-secondary);
  }
</style>
