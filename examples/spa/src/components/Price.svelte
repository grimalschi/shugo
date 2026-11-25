<script lang="ts">
  let { value }: { value: number } = $props()

  const dollars = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" })
</script>

<span class="price">{dollars.format(value)}</span>

<style>
  .price { font-variant-numeric: tabular-nums; }
</style>
