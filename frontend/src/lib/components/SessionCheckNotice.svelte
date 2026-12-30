<script lang="ts">
  import Button from '#lib/components/shared/Button.svelte';
  import ConnectionNotice from '#lib/components/shared/ConnectionNotice.svelte';
  import { authFailure, initAuth } from '#lib/stores/auth.ts';

  // Shown on a page that needs a session when the check couldn't say whether there is one. The two
  // causes read differently: "can't reach" is only said when that is what happened. Sign in is
  // always here, so no cause leaves a dead end: Settings may be the only remedy for what went wrong.
  // The same look as every "can't reach HOPS" notice (shared/ConnectionNotice).
  let { waiting, onSignIn }: { waiting: string; onSignIn: () => void } = $props();
</script>

<ConnectionNotice
  icon={$authFailure === null ? 'mdi:cloud-off-outline' : 'mdi:alert-circle-outline'}
  title={$authFailure === null ? "Can't reach the HOPS server" : "Couldn't check your sign-in"}
  detail={$authFailure === null ? waiting : $authFailure}
  onretry={() => initAuth()}
>
  {#snippet actions()}
    <Button variant="secondary" size="small" onclick={onSignIn}>Sign in</Button>
  {/snippet}
</ConnectionNotice>
