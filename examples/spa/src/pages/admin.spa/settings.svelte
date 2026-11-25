<script lang="ts">
  let dark = $state(localStorage.getItem("dark") === "yes")

  $effect(() => localStorage.setItem("dark", dark ? "yes" : "no"))
</script>

<svelte:head><title>Settings</title></svelte:head>

<h1>Settings</h1>
<label><input type="checkbox" bind:checked={dark}> Dark</label>
