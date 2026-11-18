<script lang="ts">
  /**
   * THE search box for a list (UI rulebook 28, same-job audit D8): a type="search" box labelled
   * "Search", whose placeholder lists what is searched and ends with "…". The list's no-match line
   * (EmptyState) has the Clear button and puts focus back here (`bind:input`).
   */
  interface Props {
    value?: string;
    /** What is searched, ending "…" ("Name, or where it is used…"). */
    placeholder: string;
    /** The <input>, for Clear to put focus back. */
    input?: HTMLInputElement;
    id?: string;
    /** The layout class the list's toolbar gives its fields (e.g. "field grow"). */
    class?: string;
    oninput?: (text: string) => void;
  }

  let { value = $bindable(''), placeholder, input = $bindable(), id, class: className = '', oninput }: Props = $props();
</script>

<label class="search-field {className}">
  <span>Search</span>
  <input
    bind:this={input}
    {id}
    type="search"
    {placeholder}
    autocomplete="off"
    bind:value
    oninput={() => oninput?.(value)}
  />
</label>

<style>
  .search-field {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
    flex: 1 1 14rem;
  }
  .search-field input {
    width: 100%;
    min-width: 0;
  }
</style>
