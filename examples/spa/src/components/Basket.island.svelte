<script lang="ts">
  import { untrack } from "svelte"

  let { initial }: { initial: number } = $props()
  let quantity = $state(untrack(() => initial))
</script>

<p>In your basket: {quantity}</p>
<button onclick={() => quantity++}>Add to basket</button>
