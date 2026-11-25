<script lang="ts">
  import { page } from "shugo"

  let name = $state("")

  function enter(event: SubmitEvent) {
    event.preventDefault()
    localStorage.setItem("name", name)
    const next = page.url.searchParams.get("next") ?? "/admin"
    const target = URL.canParse(next, location.origin) ? new URL(next, location.origin) : null
    const inAdmin = target?.origin === location.origin &&
      (target.pathname === "/admin" || target.pathname.startsWith("/admin/"))
    location.replace(inAdmin ? target.href : "/admin")
  }
</script>

<svelte:head><title>Log in</title></svelte:head>

<h1>Log in</h1>
<form onsubmit={enter}>
  <label>Name <input bind:value={name} required></label>
  <button>Log in</button>
</form>
