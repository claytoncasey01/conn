<script lang="ts">
  import { openTool } from './live.svelte.ts'
  import { opener } from './opener.svelte.ts'
  import type { ToolSession } from './types.ts'

  let { row }: { row: ToolSession } = $props()

  const terminal = opener(() => openTool(row))
</script>

<div>
  <button onclick={terminal.open} disabled={terminal.disabled}>
    <span data-content>{terminal.opening ? 'Opening…' : 'Open in Rex'}</span>
    <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true">
      <path d="M3 13 13 3M4 3h9v9" fill="none" stroke="currentColor" stroke-width="1.6" />
    </svg>
  </button>
  {#if terminal.result}
    {@const result = terminal.result}
    <p role={result.ok ? 'status' : 'alert'} data-content>{result.ok ? result.text : result.error}</p>
  {/if}
</div>

<style>
  button { display: inline-flex; align-items: center; gap: 10px; min-height: 40px; padding: 0 16px; border-radius: var(--radius); background: var(--ac); color: var(--onac); border: none; cursor: pointer; font-weight: 600; }
  button:disabled { cursor: default; opacity: .65; }
  p { color: var(--tx); font-size: 13px; overflow-wrap: anywhere; }
</style>
