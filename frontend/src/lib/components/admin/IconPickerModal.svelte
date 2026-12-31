<script lang="ts">
  /**
   * THE icon picker ("Choose an icon"), opened only by the one icon editor (IconEditModal, through
   * Browse; a grep guard, oneIconWay.test.ts, keeps it so). It is Settings › Icons' own list (PictureList)
   * in choose mode, so the same search gives the same icons, in the same order: the one list of yours and
   * every built-in icon (Dashboard Icons, Material Design, Simple Icons, Font Awesome and Iconoir; every one works
   * with no internet). Choose on a row picks it and
   * closes the picker (a click chooses, so there is no Save and no Cancel: the × closes it).
   *
   * In place it uploads and adds From address, always into Uploads (owner rulings Task 90 and Task 95:
   * no upload chooses its category, anywhere, and no add-a-category form here; one line under Upload says where
   * they go and that an icon's Edit… moves it), and edits and deletes your icons. Adding, renaming and
   * deleting categories happen only on Settings › Icons, through the manage link under the Category
   * drop-down.
   */
  import Modal from '#lib/components/shared/Modal.svelte';
  import ManageLink from '#lib/components/shared/ManageLink.svelte';
  import PictureList from './PictureList.svelte';
  import type { PictureRow } from '#lib/generated/wire.ts';

  interface Props {
    /** The pointer the open dialog holds now (marked Chosen). */
    current?: string;
    /** The tile's, folder's or tab's name: an upload's name when its file gives none. */
    ownerName?: string;
    /** Choose on a row (or an upload or From address made here): the row, whose entry the dialog keeps. */
    onSelect: (row: PictureRow) => void;
    onCancel: () => void;
    /** One of your icons was deleted here (its row): the dialog checks it against the pointer or picture it holds. */
    onDeleted?: (row: PictureRow) => void;
  }

  let { current = '', ownerName = '', onSelect, onCancel, onDeleted }: Props = $props();
  /** A change the list started is on its way (an upload, From address, a delete): the picker can't be closed. */
  let working = $state(false);
</script>

<!-- Above the dialog that opens it (the icon editor). -->
<Modal id="icon-picker" title="Choose an icon" titleIcon="mdi:emoticon-outline" onClose={onCancel} onBeforeClose={() => !working} size="xlarge" zIndex="var(--z-modal-overlay)">
  <div class="picker-body" data-icon-picker>
    <PictureList
      kind="icon"
      bind:working
      mode="choose"
      onchoose={onSelect}
      chosen={current ? [current] : []}
      ondeleted={onDeleted}
      {ownerName}
      dialogZ="var(--z-modal-critical)"
    >
      {#snippet belowToolbar()}
        <!-- Renaming categories and the rest this picker doesn't do are on Settings › Icons. -->
        <ManageLink to="icons" />
      {/snippet}
    </PictureList>
  </div>
</Modal>

<style>
  .picker-body {
    display: flex;
    flex-direction: column;
  }
</style>
