<script lang="ts" module>
  import { CATEGORY_PAGES, MANAGE_CATEGORIES, manageCategoriesHref, type CategoryKind } from '#lib/icons/categoryIcon.ts';

  /**
   * Where each kind of category is managed: THE Manage categories dialog of its Settings page (Task 96),
   * which the address `?manage=categories` opens. One set of words, as text or as a link.
   */
  const place = (kind: CategoryKind) => ({
    href: manageCategoriesHref(kind),
    text: `Categories are managed in ${CATEGORY_PAGES[kind].place} › ${MANAGE_CATEGORIES.label}.`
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
   * THE "where categories are managed" line (consistency P1). The rule for pickers and dialogs: a
   * picker chooses, uploads, edits and deletes its own pictures; adding, editing and deleting categories
   * is done in the Settings page's Manage categories dialog. It sits under every category drop-down in a
   * dialog.
   *
   * The rule for the link (owner ruling, Task 123): HOPS never opens itself in a new browser tab, and a
   * link is only where following it can't end an edit. Inside anything opened while editing (the tile,
   * note, folder, tab and dashboard dialogs and the icon and background pickers they open) and inside any
   * other dialog with unsaved changes, the words are plain text (the default): following a link there
   * would leave the dialog, or take the edit away. `link` makes them an ordinary same-tab link, only on a
   * page with no edit or dialog open (the Discovery results page). The look is app.css .manage-link and
   * .settings-link.
   */
  interface Props {
    to: ManagePlace;
    /** An ordinary link in the same tab: only where following it can't end an edit. */
    link?: boolean;
  }

  let { to, link = false }: Props = $props();
  const where = $derived(MANAGE_PLACES[to]);
</script>

<p class="manage-link" data-manage-link={to}>
  {#if link}
    <a class="settings-link" href={where.href}>{where.text}</a>
  {:else}
    {where.text}
  {/if}
</p>
