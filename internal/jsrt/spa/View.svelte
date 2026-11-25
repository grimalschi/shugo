<script>
  import Failed from "shugo:spa-failed";
  import { broke, shown } from "shugo:spa-state";
</script>

<!-- A layout shows the next part as its children. A part that fails ends in
     its place: the layouts around it stay, with the way out of it. -->
{#snippet level(i)}
  {@const part = shown.parts[i]}
  {#if part}
    {#key part.key}
      <svelte:boundary
        onerror={(error) => {
          broke(i);
          reportError(error);
        }}
      >
        {#if i < shown.parts.length - 1}
          <part.component>{@render level(i + 1)}</part.component>
        {:else}
          <part.component />
        {/if}
        {#snippet failed(error)}<Failed {error} />{/snippet}
      </svelte:boundary>
    {/key}
  {/if}
{/snippet}

{@render level(0)}
