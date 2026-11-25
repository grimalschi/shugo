<script lang="ts">
  import { products } from "./api"

  const all = products()
</script>

<svelte:head><title>Dashboard</title></svelte:head>

<h1>Dashboard</h1>
{#await all then all}
  <p>{all.length} products. <a href="/admin/products/1">The first one</a>, <a href="/admin/reports">a broken link</a></p>
{:catch error}
  <p>{error.message}</p>
{/await}
