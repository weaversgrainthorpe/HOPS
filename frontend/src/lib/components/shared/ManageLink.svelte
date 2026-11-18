<script lang="ts" module>
  /**
   * Where each kind of thing is managed, and what can be done there: one set of words for every link.
   * The page is a Settings page; its "Your categories" section is #your-categories.
   */
  export const MANAGE_PLACES = {
    'discovery-categories': {
      href: '/settings/discovery/detectors#your-categories',
      text: 'Manage categories in Settings › Discovery › Detectors',
      does: 'add, rename, change icon, delete'
    },
    backgrounds: {
      href: '/settings/backgrounds',
      text: 'Manage your backgrounds in Settings › Backgrounds',
      does: 'where each picture is used, rename, delete; add, rename and delete categories'
    },
    icons: {
      href: '/settings/icons',
      text: 'Manage your icons in Settings › Icons',
      does: 'where each icon is used, rename, delete; add, rename and delete categories'
    }
  } as const;
  export type ManagePlace = keyof typeof MANAGE_PLACES;
</script>

<script lang="ts">
  /**
   * THE "manage it in Settings" link (consistency P1). The rule for pickers and dialogs: a picker
   * chooses, uploads and deletes its own pictures; managing categories and everything else is done on
   * the Settings page this links to. It sits under every category drop-down in a dialog. From a dialog
   * it opens in a new browser tab (`newTab`, the default), so the dialog and its unsaved changes stay as
   * they are. The look is app.css .manage-link and .settings-link.
   */
  interface Props {
    to: ManagePlace;
    newTab?: boolean;
  }

  let { to, newTab = true }: Props = $props();
  const place = $derived(MANAGE_PLACES[to]);
</script>

<p class="manage-link" data-manage-link={to}>
  {#if newTab}
    <a class="settings-link" href={place.href} target="_blank" rel="noopener">{place.text}</a>
  {:else}
    <a class="settings-link" href={place.href}>{place.text}</a>
  {/if}
  ({place.does})
</p>
