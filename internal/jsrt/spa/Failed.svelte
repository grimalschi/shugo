<script>
  let { error } = $props();
</script>

<h1>Error</h1>
<p>{error?.message ?? error}</p>
