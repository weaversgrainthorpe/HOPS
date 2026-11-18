<script lang="ts">
  /**
   * THE "Tick all" for a list of rows with tick boxes (UI rulebook 48, same-job audit D9): one tick box
   * that ticks or unticks the rows shown. With a search or filter on it says "Tick all shown": ticked rows
   * the filter hides stay ticked, and the list says how many (its own sentence, next to it).
   */
  interface Props {
    /** Every row shown is ticked. */
    checked: boolean;
    /** Some rows shown are ticked, not all. */
    some?: boolean;
    /** A search or filter hides some rows. */
    filtered?: boolean;
    disabled?: boolean;
    onchange: (on: boolean) => void;
  }

  let { checked, some = false, filtered = false, disabled = false, onchange }: Props = $props();
</script>

<label class="tick-all" data-tick-all>
  <input type="checkbox" {checked} indeterminate={some && !checked} {disabled} onchange={(e) => onchange(e.currentTarget.checked)} />
  {filtered ? 'Tick all shown' : 'Tick all'}
</label>

<style>
  .tick-all {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    white-space: nowrap;
    cursor: pointer;
  }
</style>
