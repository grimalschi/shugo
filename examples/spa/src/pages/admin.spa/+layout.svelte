<script lang="ts">
  import { page } from "shugo"
  import "../../styles/admin.css"

  let { children } = $props()

  const name = localStorage.getItem("name")
  if (!name) {
    const { pathname, search, hash } = page.url
    const query = new URLSearchParams({ next: pathname + search + hash })
    location.replace(`/login?${query}`)
  }

  let note = $state("")
  const screens = { "/admin": "Dashboard", "/admin/products": "Products", "/admin/settings": "Settings" }

  function leave() {
    localStorage.removeItem("name")
    location.assign("/login")
  }
</script>

{#if name}
  <div class="admin">
    <nav aria-label="Admin">
      {#each Object.entries(screens) as [address, title]}
        <a href={address} aria-current={page.url.pathname === address ? "page" : undefined}>{title}</a>
      {/each}
      <a href="/">Shop</a>
      <label>Note <input bind:value={note}></label>
      <button onclick={leave}>Log out, {name}</button>
    </nav>
    <main>{@render children()}</main>
  </div>
{/if}
