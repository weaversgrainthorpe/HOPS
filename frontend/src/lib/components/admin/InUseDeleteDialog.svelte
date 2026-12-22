<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE "delete something that is in use" question, shared by icons (IconManageDialogs), background
   * pictures (BackgroundDeleteDialogs) and helper computers (Settings › HOPS helpers' Remove from HOPS,
   * refused: see below), so all ask it the same way:
   *   - every place that uses it, each with Locate where it can be shown;
   *   - "If you delete it: …", what those places show afterwards;
   *   - Cancel, or "Delete anyway".
   * Refused (`refused`, a helper computer a tile uses: owner ruling 1.8, no Remove anyway): the same places, then
   * what to do instead of what deleting does, and Cancel only. `more` counts the places HOPS named but didn't list.
   * Locate reveals the place, then closes the question (as Search's Locate does), so the place is never
   * left under the dialog, even when it is on this same page (an icon category on Settings › Icons).
   * Nothing is deleted: it is the same as Cancel.
   * `locate` false (a picker, opened while editing): each place is its line only, with no Locate, by
   * ManageLink's rule (Task 123): nothing that would leave the edit, only where following it can't end one.
   * The question that comes before it (unused, or where it is used couldn't be checked) is
   * `unusedDeleteText` / `uncheckedDeleteText` in lib/utils/deleteQuestions.
   */
  import Modal from '$lib/components/shared/Modal.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import PlacesList, { type Place } from '$lib/components/shared/PlacesList.svelte';
  import { goto } from '$app/navigation';
  import { toast } from '$lib/stores/toast';
  import { dashboardHref } from '$lib/stores/config';
  import { countWords } from '$lib/utils/formatCount';
  import type { UsagePlace } from '$lib/usage/places';

  interface Props {
    id: string;
    /** `Delete "Name"?` */
    title: string;
    /** Each place that uses it: its line, and where Locate goes (iconPlace / pictureBackgroundPlace). */
    places: Array<{ label: string; usage: UsagePlace }>;
    /** What the places show once it is gone (after "If you delete it: "). */
    afterText: string;
    /** The verb, where it isn't a delete: "If you <verb> it", "<Verb> anyway". */
    verb?: string;
    /** Said first, when it matters ("It has been put on a dashboard since this list was read."). */
    note?: string;
    /** A failed delete, shown in the dialog. */
    error?: string;
    busy?: boolean;
    zIndex?: string;
    /** Locate on each place (default). False inside anything opened while editing: Locate would leave the edit. */
    locate?: boolean;
    /** It can't be deleted while in use: what to do instead (shown in place of afterText), and no delete button. */
    refused?: string;
    /** Places in use beyond `places` (named by count only), and what each is ("tile"). */
    more?: number;
    moreWhat?: string;
    oncancel: () => void;
    ondelete?: () => void;
  }

  let { id, title, places, afterText, verb = 'delete', note = '', error = '', busy = false, zIndex, locate = true, refused = '', more = 0, moreWhat = 'place', oncancel, ondelete }: Props = $props();
  let total = $derived(places.length + more);
  // Tiles are said as tiles; a mix (a tab, a folder, a Settings page) as places.
  let what = $derived(places.every((p) => p.usage.kind === 'tile') && (more === 0 || moreWhat === 'tile') ? 'tile' : 'place');

  // Locate: a tab or folder is shown on its dashboard, a tile is found there, a dashboard is opened.
  function listed(label: string, u: UsagePlace, at: number): Place {
    const t = u.tile;
    const key = `${at}:${u.key}`;
    if (!locate) return { key, label };
    if (u.locate) return { key, label, locate: u.locate };
    if (u.settingsHref) {
      const href = u.settingsHref;
      return { key, label, open: () => goto(href).catch((e) => toast.error(`Couldn't open ${href}: ${errorReason(e)}`)) };
    }
    if (t) return { key, label, locate: { kind: 'tile', id: t.id, dashboardId: t.dashboardId, dashboardPath: t.dashboardPath, dashboardName: t.dashboardName, tabId: t.tabId, folderIds: t.folderIds } };
    if (u.dashboardPath !== undefined) {
      const path = u.dashboardPath;
      const name = u.dashboardName ?? '';
      return {
        key,
        label,
        open: () => goto(dashboardHref(path)).catch((e) => toast.error(`Couldn't open "${name}": ${errorReason(e)}`))
      };
    }
    return { key, label };
  }
  let shown = $derived(places.map((p, i) => listed(p.label, p.usage, i)));
</script>

<Modal {id} {title} titleIcon="mdi:alert-circle-outline" onClose={oncancel} size="medium" {zIndex}>
  <div class="dialog-form">
    <p>{#if note}{note}{' '}{/if}It is used by {total === 1 ? `this ${what}` : `these ${countWords(total, what)}`}:</p>
    <PlacesList label="Where it is used" places={shown} onlocate={oncancel} />
    {#if more > 0}<p>…and {countWords(more, `more ${moreWhat}`)}.</p>{/if}
    {#if refused}<p>{refused}</p>{:else}<p>If you {verb} it: {afterText}</p>{/if}
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
  </div>
  {#snippet footer()}
    <ActionButton action="cancel" onclick={oncancel} />
    {#if !refused && ondelete}
      <ActionButton action="delete" label={`${verb[0].toUpperCase()}${verb.slice(1)} anyway`} {busy} onclick={ondelete} />
    {/if}
  {/snippet}
</Modal>
