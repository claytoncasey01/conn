<script lang="ts">
  import { live, openTerminal } from './live.svelte.ts'

  let { id, name }: { id: string; name: string } = $props()

  let opening = $state(false)
  let result = $state<Awaited<ReturnType<typeof openTerminal>> | null>(null)

  async function open() {
    if (opening || !live.connected) return
    opening = true
    result = null
    result = await openTerminal(id)
    opening = false
  }
</script>

<button type="button" onclick={open} disabled={opening || !live.connected} aria-label="Open the terminal of {name}">Open terminal</button>
{#if result}
  <span role={result.ok ? 'status' : 'alert'} class:bad={!result.ok} data-content>{result.ok ? result.text : result.error}</span>
{/if}

<style>
  button { font: inherit; cursor: pointer; color: var(--tx); background: transparent; border: 1px var(--border-style) var(--line2); padding: 6px 10px; border-radius: var(--radius); font-size: 12px; }
  button:disabled { cursor: default; opacity: .65; }
  span { font-size: 11px; color: var(--mu); overflow-wrap: anywhere; }
  .bad { color: color-mix(in oklab, var(--bad) 55%, var(--bright)); }
</style>
