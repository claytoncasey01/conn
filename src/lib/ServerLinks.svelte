<script lang="ts">
  import { serverLinks } from './servers.ts'

  let { ports }: { ports?: number[] } = $props()

  const shown = $derived(serverLinks(ports))
</script>

{#each shown.links as server (server.port)}
  <a href={server.url} target="_blank" rel="noopener noreferrer" aria-label="Open the server on port {server.port}" data-content>localhost:{server.port} ↗</a>
{/each}
{#if shown.more > 0}
  <span data-content>+{shown.more} more</span>
{/if}

<style>
  a { font-size: 12px; color: color-mix(in oklab, var(--ac) 60%, var(--bright)); text-decoration: none; white-space: nowrap; }
  a:hover { text-decoration: underline; }
  span { font-size: 11px; color: var(--mu); }
</style>
