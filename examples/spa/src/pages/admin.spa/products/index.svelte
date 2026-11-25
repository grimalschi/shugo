<script lang="ts">
  import { page } from "shugo"
  import Price from "@/components/Price.svelte"
  import { products } from "../api"

  const size = 5
  const all = products()
  const requested = $derived(Number(page.url.searchParams.get("page") ?? 1))
  const current = $derived(Number.isSafeInteger(requested) && requested > 0 ? requested : 1)
  const q = $derived(page.url.searchParams.get("q") ?? "")

  // The address holds what is shown, so Back, reload and a link keep it.
  function link(changes: Record<string, string>) {
    const query = new URLSearchParams(page.url.search)
    for (const [name, value] of Object.entries(changes)) query.set(name, value)
    return "?" + query
  }
</script>

<svelte:head><title>Products</title></svelte:head>

<h1>Products</h1>
<label>
  Search by title
  <input type="search" value={q} oninput={(event) => history.replaceState(null, "", link({ q: event.currentTarget.value, page: "1" }))}>
</label>
{#await all}
  <p>Loading…</p>
{:then all}
  {@const found = all.filter((one) => one.title.toLowerCase().includes(q.toLowerCase()))}
  <ul>
    {#each found.slice((current - 1) * size, current * size) as product (product.id)}
      <li><a href="/admin/products/{product.id}">{product.title}</a> <Price value={product.price} /></li>
    {/each}
  </ul>
  <p>
    {#if current > 1}<a href={link({ page: String(current - 1) })}>Previous</a>{/if}
    Page {current}
    {#if current * size < found.length}<a href={link({ page: String(current + 1) })}>Next</a>{/if}
  </p>
{:catch error}
  <p>{error.message}</p>
{/await}
