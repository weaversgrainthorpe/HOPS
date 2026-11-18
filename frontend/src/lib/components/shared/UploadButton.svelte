<script lang="ts">
  /**
   * THE upload button, everywhere HOPS takes a file: Settings › Icons and Settings › Backgrounds
   * ("Upload icons", "Upload backgrounds"), the icon and background pickers, the icon editor and
   * Backups ("Upload a backup"): one component, so every upload has the same icon, style, spinner and
   * label pattern. It opens the file chooser (several files at a time unless `multiple` is false) and
   * hands the chosen files to `onfiles`; the input is cleared, so choosing the same file again
   * uploads it again.
   */
  import Button from './Button.svelte';

  interface Props {
    /** What is uploaded: the button reads "Upload <what>" ("icons", "backgrounds", "a backup"). */
    what: string;
    /** The whole label, where "Upload <what>" doesn't fit ("Upload into Network"). */
    label?: string;
    /** Several files at once (default), or one (the icon editor, Backups). */
    multiple?: boolean;
    /** Primary (default), or secondary beside other secondary buttons (Backups). */
    variant?: 'primary' | 'secondary';
    /** The file input's accessible name ("Choose icon images to upload"). */
    inputLabel: string;
    accept: readonly string[];
    uploading?: boolean;
    disabled?: boolean;
    onfiles: (files: File[]) => void;
  }

  let { what, label, multiple = true, variant = 'primary', inputLabel, accept, uploading = false, disabled = false, onfiles }: Props = $props();

  let input = $state<HTMLInputElement | null>(null);

  function changed(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const files = Array.from(el.files ?? []);
    el.value = '';
    if (files.length > 0) onfiles(files);
  }
</script>

<Button {variant} icon="mdi:upload" class="upload-button" onclick={() => input?.click()} loading={uploading} disabled={uploading || disabled}>{label ?? `Upload ${what}`}</Button>
<input bind:this={input} class="file-input" type="file" {multiple} accept={accept.join(',')} onchange={changed} aria-label={inputLabel} />

<style>
  .file-input {
    display: none;
  }
</style>
