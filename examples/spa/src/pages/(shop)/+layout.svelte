<script lang="ts">
  import "../../styles/shop.css"

  let { children } = $props()
</script>

<header><a href="/">Shop</a> <a href="/admin">For the staff</a></header>
<main>{@render children()}</main>
