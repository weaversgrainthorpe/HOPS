<script lang="ts" module>
  import { CATEGORY_PAGES, MANAGE_CATEGORIES, manageCategoriesHref, type CategoryKind } from '$lib/icons/categoryIcon';

  /**
   * Where each kind of category is managed: THE Manage categories dialog of its Settings page (Task 96),
   * which the address `?manage=categories` opens. One set of words for every link.
   */
  const place = (kind: CategoryKind) => ({
    href: manageCategoriesHref(kind),
    text: `${MANAGE_CATEGORIES.label} in ${CATEGORY_PAGES[kind].place}`
  });
  export const MANAGE_PLACES = {
    'discovery-categories': place('detector'),
    backgrounds: place('background'),
    icons: place('icon')
  } as const;
  export type ManagePlace = keyof typeof MANAGE_PLACES;
</script>

<script lang="ts">
  /**
   * THE "manage categories in Settings" link (consistency P1). The rule for pickers and dialogs: a
   * picker chooses, uploads, edits and deletes its own pictures; adding, editing and deleting categories
   * is done in the Settings page's Manage categories dialog, which this link opens. It sits under every
   * category drop-down in a dialog. From a dialog it opens in a new browser tab (`newTab`, the default),
   * so the dialog and its unsaved changes stay as they are. The look is app.css .manage-link and .settings-link.
   */
  interface Props {
    to: ManagePlace;
    newTab?: boolean;
  }

  let { to, newTab = true }: Props = $props();
  const link = $derived(MANAGE_PLACES[to]);
</script>

<p class="manage-link" data-manage-link={to}>
  {#if newTab}
    <a class="settings-link" href={link.href} target="_blank" rel="noopener">{link.text}</a>
  {:else}
    <a class="settings-link" href={link.href}>{link.text}</a>
  {/if}
</p>
