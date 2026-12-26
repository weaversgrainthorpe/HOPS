<script lang="ts">
  import Icon from '@iconify/svelte';
  import CloseButton from './CloseButton.svelte';
  import { focusTrap } from '$lib/utils/focusTrap';
  import { portal } from '$lib/utils/portal';
  import { backdropClose } from '$lib/utils/backdropClose';
  import { dialogContentKeydown, dialogWindowEscape } from '$lib/utils/dialogKeys';
  import type { Snippet } from 'svelte';

  interface Props {
    /** Unique ID for the modal (used for aria-labelledby) */
    id: string;
    /** Title displayed in the modal header */
    title?: string;
    /**
     * The name of the thing the dialog edits, shown after "title: " (utils/editTitle). A long one is
     * cut with …, its full text in the title attribute; the accessible name is the whole title.
     */
    titleName?: string;
    /** Icon to display next to the title (Iconify format) */
    titleIcon?: string;
    /** Close callback function */
    onClose: () => void;
    /**
     * One of the four dialog sizes (UI rulebook 31): small 420 px (sign-in, QR code, questions, Edit
     * picture), medium 560 px (the default: tile, folder, tab and most others), large 760 px (detector,
     * script output, compare), xlarge 1000 px (Dashboard, Background, the icon picker).
     */
    size?: 'small' | 'medium' | 'large' | 'xlarge';
    /** Z-index CSS variable name (default: --z-modal) */
    zIndex?: string;
    /** Whether to show the close button (default: true) */
    showCloseButton?: boolean;
    /** Additional CSS class for the modal content */
    contentClass?: string;
    /** Header slot content (overrides title) */
    header?: Snippet;
    /** Default slot content (modal body) */
    children: Snippet;
    /** Footer slot content */
    footer?: Snippet;
    /** Called before close - return false to prevent closing (e.g. to close a nested modal first) */
    onBeforeClose?: () => boolean;
    /**
     * Selector (inside the dialog) of the element to focus on open. Default: the first field of the body (rulebook 29),
     * or the first focusable element (the ×) of a dialog with none.
     */
    initialFocus?: string;
    /**
     * What Escape does, when it is not simply "close" (the icon picker closes an open form first).
     * The close button and the backdrop still close the dialog.
     */
    onEscape?: () => void;
    /**
     * Every keydown inside the dialog (header, body and footer), before Escape handling: e.g.
     * Ctrl+Enter saves wherever focus is. Call preventDefault() to stop the default handling.
     */
    onKeydown?: (e: KeyboardEvent) => void;
  }

  let {
    id,
    title = '',
    titleName,
    titleIcon,
    onClose,
    size = 'medium',
    zIndex = 'var(--z-modal)',
    showCloseButton = true,
    contentClass = '',
    header,
    children,
    footer,
    onBeforeClose,
    initialFocus,
    onEscape,
    onKeydown
  }: Props = $props();

  const SIZES = { small: '420px', medium: '560px', large: '760px', xlarge: '1000px' } as const;

  function tryClose() {
    if (onBeforeClose && onBeforeClose() === false) return;
    onClose();
  }

  function escape() {
    if (onEscape) onEscape();
    else tryClose();
  }

  let contentEl = $state<HTMLElement>();

  // Escape is handled on the content element (the focused, innermost dialog closes; no key
  // leaves it — see dialogKeys). The window listener is the fallback for focus outside every
  // dialog, and only the topmost dialog acts on it.
  function handleWindowKeydown(e: KeyboardEvent) {
    dialogWindowEscape(e, contentEl, escape);
  }
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div
  use:portal
  use:backdropClose={tryClose}
  class="modal-backdrop"
  style:--modal-z-index={zIndex}
>
  <div
    bind:this={contentEl}
    class="modal-content {contentClass}"
    onclick={(e) => e.stopPropagation()}
    onkeydown={(e) => { onKeydown?.(e); dialogContentKeydown(e, escape); }}
    role="dialog"
    aria-modal="true"
    aria-labelledby="{id}-title"
    tabindex="-1"
    use:focusTrap={{ initialFocus, fieldsIn: ':scope > .modal-body' }}
    data-size={size}
    style:--modal-max-width={SIZES[size]}
  >
    {#if header || title}
      <div class="modal-header">
        {#if header}
          <!-- A header of its own (a logo, a line under the title): its heading carries id="{id}-title". -->
          <div class="header-content">{@render header()}</div>
        {:else}
          <h2 id="{id}-title">
            {#if titleIcon}
              <Icon icon={titleIcon} width="28" />
            {/if}
            {#if titleName}
              <span class="title-text" title={titleName}>{title}: {titleName}</span>
            {:else}
              {title}
            {/if}
          </h2>
        {/if}
        {#if showCloseButton}
          <CloseButton onclick={tryClose} />
        {/if}
      </div>
    {/if}

    <div class="modal-body">
      {@render children()}
    </div>

    {#if footer}
      <div class="modal-footer">
        {@render footer()}
      </div>
    {/if}
  </div>
</div>

<style>
  .modal-backdrop {
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    bottom: 0;
    background: rgba(0, 0, 0, 0.7);
    backdrop-filter: blur(4px);
    display: flex;
    align-items: flex-start;
    justify-content: center;
    z-index: var(--modal-z-index, var(--z-modal));
    padding: 2rem 1rem;
  }

  .modal-content {
    background: var(--bg-secondary);
    border-radius: 0.75rem;
    width: 100%;
    max-width: var(--modal-max-width, 560px);
    max-height: 85vh;
    display: flex;
    flex-direction: column;
    overflow: hidden;
    box-shadow: 0 20px 25px -5px rgba(0, 0, 0, 0.3);
    animation: modalSlideIn 0.2s ease-out;
  }

  @keyframes modalSlideIn {
    from {
      opacity: 0;
      transform: translateY(-10px) scale(0.98);
    }
    to {
      opacity: 1;
      transform: translateY(0) scale(1);
    }
  }

  .modal-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 1.25rem 1.5rem;
    border-bottom: 1px solid var(--border);
    flex-shrink: 0;
  }

  .header-content {
    flex: 1;
    min-width: 0;
  }

  .modal-header h2 {
    margin: 0;
    font-size: 1.5rem;
    font-weight: 600;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--text-primary);
    min-width: 0;
  }

  .modal-header h2 > :global(svg) {
    flex-shrink: 0;
  }

  /* A title that names the thing (titleName): one line, a long name cut with …. */
  .title-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .modal-body {
    flex: 1;
    overflow-y: auto;
    padding: 1.5rem;
  }

  .modal-footer {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: 0.75rem;
    padding: 1rem 1.5rem;
    border-top: 1px solid var(--border);
    flex-shrink: 0;
  }

  @media (max-width: 480px) {
    /* The whole dialog, footer included, fits the visible screen (dvh: the area a phone's
       browser bars leave; vh is the fallback). The backdrop's top and bottom padding is 2rem each. */
    .modal-content {
      max-height: calc(100vh - 4rem);
      max-height: calc(100dvh - 4rem);
      border-radius: 0;
    }
  }
</style>
