<script lang="ts">
  import { products } from "@/lib/products"
  import Basket from "@/components/Basket.island.svelte"
  import Price from "@/components/Price.svelte"
</script>

<svelte:head><title>Shop</title></svelte:head>

<h1>Shop</h1>
<ul>
  {#each products as product}
    <li>{product.title} <Price value={product.price} /></li>
  {/each}
</ul>
<Basket initial={1} />
