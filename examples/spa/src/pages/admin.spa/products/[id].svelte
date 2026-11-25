<script lang="ts">
  import { page } from "shugo"
  import { product } from "../api"
  import NotFound from "../404.svelte"

  const id = page.params.id
  const priceKey = `price ${id}`
  let price = $state<number>()
  const found = product(id).then((one) => {
    if (one) price = Number(localStorage.getItem(priceKey) ?? one.price)
    return one
  })
</script>

{#await found}
  <p>Loading…</p>
{:then product}
  {#if product}
    <h1>{product.title}</h1>
    <label>Price <input type="number" bind:value={price} onchange={() => {
      if (price === undefined) localStorage.removeItem(priceKey)
      else localStorage.setItem(priceKey, String(price))
    }}></label>
    <p><a href="/admin/products/{product.id + 1}">The next product</a></p>
  {:else}
    <NotFound />
  {/if}
{:catch error}
  <p>{error.message}</p>
{/await}
