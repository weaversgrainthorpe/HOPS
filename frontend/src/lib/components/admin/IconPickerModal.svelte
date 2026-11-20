<script lang="ts">
  /**
   * THE icon picker ("Choose an icon"), opened only by the one icon editor (IconEditModal, through
   * Browse; a grep guard, oneIconWay.test.ts, keeps it so). It is Settings › Icons' own list (IconList)
   * in choose mode, so the same search gives the same icons, in the same order, from the same sources:
   * Your icons, then every built-in icon (Dashboard Icons, the Icon library, Material Design and Simple
   * Icons; one not in the offline bundle carries the "Online only" mark). Choose on a row picks it and
   * closes the picker (a click chooses, so there is no Save and no Cancel: the × closes it).
   *
   * In place it uploads and adds From address, always into Uploads (owner rulings Task 90 and Task 95:
   * no upload chooses its category, anywhere, and no add-a-category form here; one line under Upload says where
   * they go and that an icon's Edit… moves it), and edits and deletes your icons. Adding, renaming and
   * deleting categories happen only on Settings › Icons, through the manage link under the Category
   * drop-down.
   */
  import Modal from '$lib/components/shared/Modal.svelte';
  import ManageLink from '$lib/components/shared/ManageLink.svelte';
  import IconList, { type IconChoice } from './IconList.svelte';
  import type { Icon as IconRow } from '$lib/utils/api';

  interface Props {
    currentIcon?: string;
    currentImageUrl?: string;
    onSelect: (selection: IconChoice) => void;
    onCancel: () => void;
    /**
     * The icon the open dialog uses was deleted here (its image is gone): the dialog says so and
     * falls back to its default icon.
     */
    onCurrentDeleted?: (icon: IconRow) => void;
    /** Any icon deleted here. */
    onAnyDeleted?: (icon: IconRow) => void;
  }

  let { currentIcon, currentImageUrl, onSelect, onCancel, onCurrentDeleted, onAnyDeleted }: Props = $props();
</script>

<!-- Above the dialog that opens it (the icon editor). -->
<Modal id="icon-picker" title="Choose an icon" titleIcon="mdi:emoticon-outline" onClose={onCancel} size="xlarge" zIndex="var(--z-modal-overlay)">
  <div class="picker-body" data-icon-picker>
    <IconList
      mode="choose"
      onchoose={onSelect}
      current={{ icon: currentIcon, imageUrl: currentImageUrl }}
      {onCurrentDeleted}
      {onAnyDeleted}
      dialogZ="var(--z-modal-critical)"
    >
      {#snippet belowToolbar()}
        <!-- Renaming and deleting categories (and everything else this picker doesn't do) are on Settings › Icons (a new browser tab). -->
        <ManageLink to="icons" />
      {/snippet}
    </IconList>
  </div>
</Modal>

<style>
  .picker-body {
    display: flex;
    flex-direction: column;
  }
</style>
