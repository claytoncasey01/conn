<script lang="ts">
  import { openTerminal } from './live.svelte.ts'
  import { opener } from './opener.svelte.ts'

  let { id, name }: { id: string; name: string } = $props()

  const terminal = opener(() => openTerminal(id))
</script>

<button type="button" onclick={terminal.open} disabled={terminal.disabled} aria-label="Open the terminal of {name}">Open terminal</button>
{#if terminal.result}
  {@const result = terminal.result}
  <span role={result.ok ? 'status' : 'alert'} class:bad={!result.ok} data-content>{result.ok ? result.text : result.error}</span>
{/if}

<style>
  button { font: inherit; cursor: pointer; color: var(--tx); background: transparent; border: 1px var(--border-style) var(--line2); padding: 6px 10px; border-radius: var(--radius); font-size: 12px; }
  button:disabled { cursor: default; opacity: .65; }
  span { font-size: 11px; color: var(--mu); overflow-wrap: anywhere; }
  .bad { color: color-mix(in oklab, var(--bad) 55%, var(--bright)); }
</style>
