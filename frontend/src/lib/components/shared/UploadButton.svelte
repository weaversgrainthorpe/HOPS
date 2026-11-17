<script lang="ts">
  /**
   * THE upload button of Settings › Icons and Settings › Backgrounds ("Upload icons", "Upload
   * backgrounds"): one component, so both have the same icon, style and label pattern. It opens the
   * file chooser (several files at a time) and hands the chosen files to `onfiles`; the input is
   * cleared, so choosing the same file again uploads it again.
   */
  import Button from './Button.svelte';

  interface Props {
    /** What is uploaded, plural: the button reads "Upload <what>" ("icons", "backgrounds"). */
    what: string;
    /** The file input's accessible name ("Choose icon images to upload"). */
    inputLabel: string;
    accept: readonly string[];
    uploading?: boolean;
    disabled?: boolean;
    onfiles: (files: File[]) => void;
  }

  let { what, inputLabel, accept, uploading = false, disabled = false, onfiles }: Props = $props();

  let input = $state<HTMLInputElement | null>(null);

  function changed(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const files = Array.from(el.files ?? []);
    el.value = '';
    if (files.length > 0) onfiles(files);
  }
</script>

<Button icon="mdi:upload" class="upload-button" onclick={() => input?.click()} loading={uploading} disabled={uploading || disabled}>Upload {what}</Button>
<input bind:this={input} class="file-input" type="file" multiple accept={accept.join(',')} onchange={changed} aria-label={inputLabel} />

<style>
  .file-input {
    display: none;
  }
</style>
