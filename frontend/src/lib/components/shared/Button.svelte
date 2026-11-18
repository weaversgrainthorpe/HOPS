<script lang="ts">
  import Icon from '@iconify/svelte';
  import type { Snippet } from 'svelte';
  import type { HTMLButtonAttributes } from 'svelte/elements';

  /** Any other button attribute (data-…, aria-expanded, title) passes straight through. */
  interface Props extends Omit<HTMLButtonAttributes, 'type' | 'class' | 'onclick' | 'disabled' | 'children' | 'form'> {
    /** The kind (UI rulebook 15): primary for the one main action, danger to destroy, warning for a
     *  waiting restart, secondary for everything else. There is no "ghost". */
    variant?: 'primary' | 'secondary' | 'danger' | 'warning';
    /** small: rows, toolbars and notices (app.css .btn-sm); medium: dialog footers and title rows. */
    size?: 'small' | 'medium';
    /** Whether the button takes full width */
    fullWidth?: boolean;
    /** Icon to display before the text (Iconify format) */
    icon?: string;
    /** Icon size (default: auto based on button size) */
    iconSize?: number;
    /** Whether the button is disabled */
    disabled?: boolean;
    /** Whether to show a loading spinner */
    loading?: boolean;
    /** Button type for form submission */
    type?: 'button' | 'submit' | 'reset';
    /** The form it submits, when it is outside it (a Modal footer: `form=` the form's id). */
    form?: string;
    /** Additional CSS class */
    class?: string;
    /** Accessible name — required for icon-only buttons (no children). */
    ariaLabel?: string;
    /** Click handler */
    onclick?: (e: MouseEvent) => void;
    /** Button content */
    children?: Snippet;
  }

  let {
    variant = 'primary',
    size = 'medium',
    fullWidth = false,
    icon,
    iconSize,
    disabled = false,
    loading = false,
    type = 'button',
    form,
    class: className = '',
    ariaLabel,
    onclick,
    children,
    ...rest
  }: Props = $props();

  const defaultIconSizes = {
    small: 16,
    medium: 18
  };

  const effectiveIconSize = $derived(iconSize || defaultIconSizes[size]);
  const isDisabled = $derived(disabled || loading);
</script>

<button
  {...rest}
  {type}
  {form}
  class="btn btn-{variant} {className}"
  class:btn-sm={size === 'small'}
  class:full-width={fullWidth}
  class:loading
  disabled={isDisabled}
  aria-busy={loading ? true : (rest['aria-busy'] ?? undefined)}
  aria-label={ariaLabel ?? rest['aria-label']}
  onclick={onclick}
>
  {#if loading}
    <Icon icon="mdi:loading" width={effectiveIconSize} class="spin" />
  {:else if icon}
    <Icon {icon} width={effectiveIconSize} />
  {/if}
  {#if children}
    {@render children()}
  {/if}
</button>

<style>
  /* The look is app.css's .btn-* (UI rulebook 15): this component keeps no copy of it. */
  /* A button never makes the page wider (Task 74 fix round 3): it is at most as wide as where it sits, its
     words stay on one line where there is room, and on a phone they wrap, centred, rather than overflow. */
  .btn {
    white-space: nowrap;
    max-width: 100%;
  }
  @media (max-width: 640px) {
    .btn {
      white-space: normal;
      text-align: center;
      overflow-wrap: anywhere;
    }
  }

  .full-width {
    width: 100%;
  }

  .loading {
    pointer-events: none;
  }
</style>
