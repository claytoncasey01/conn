<script lang="ts">
  import { api } from './api.ts'
  import { parseOpened } from './ask.ts'
  import { live } from './live.svelte.ts'
  import type { ToolSession } from './types.ts'

  let { row }: { row: ToolSession } = $props()
  let opening = $state(false)
  let result = $state<ReturnType<typeof parseOpened> | null>(null)

  async function open() {
    if (opening || !live.connected) return
    opening = true
    result = null
    try {
      const response = await api('/api/tools/terminal', {
        method: 'POST',
        headers: { 'x-conn': '1', 'content-type': 'application/json' },
        body: JSON.stringify({ id: row.id, tool: row.tool }),
      })
      result = parseOpened(response.status, await response.json().catch(() => null))
    } catch {
      result = { ok: false, error: 'Couldn’t reach Conn. Check the connection and try again.' }
    } finally {
      opening = false
    }
  }
</script>

<div>
  <button onclick={open} disabled={opening || !live.connected}>
    <span data-content>{opening ? 'Opening…' : 'Open in Rex'}</span>
    <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true">
      <path d="M3 13 13 3M4 3h9v9" fill="none" stroke="currentColor" stroke-width="1.6" />
    </svg>
  </button>
  {#if result}
    <p role={result.ok ? 'status' : 'alert'} data-content>{result.ok ? result.text : result.error}</p>
  {/if}
</div>

<style>
  button { display: inline-flex; align-items: center; gap: 10px; min-height: 40px; padding: 0 16px; border-radius: var(--radius); background: var(--ac); color: var(--onac); border: none; cursor: pointer; font-weight: 600; }
  button:disabled { cursor: default; opacity: .65; }
  p { color: var(--tx); font-size: 13px; overflow-wrap: anywhere; }
</style>
