<script lang="ts">
  /**
   * THE Manage categories button (owner ruling Task 96, 2026-11-20): the same words, icon, size and kind
   * on Settings › Icons and Settings › Backgrounds (beside Upload and From address) and Settings ›
   * Discovery › Detectors (beside Add detector). A secondary Button, as From address is. It opens the
   * page's CategoryManagerDialog.
   */
  import Button from '#lib/components/shared/Button.svelte';
  import { MANAGE_CATEGORIES } from '#lib/icons/categoryIcon.ts';

  interface Props {
    onclick: () => void;
  }

  let { onclick }: Props = $props();
</script>

<Button variant="secondary" icon={MANAGE_CATEGORIES.icon} {onclick} data-manage-categories="">{MANAGE_CATEGORIES.label}</Button>
