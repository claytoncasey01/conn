<script lang="ts">
  import { tick, untrack } from 'svelte'
  import type { SessionSource } from './source.svelte.ts'
  import { fetchEntryAgent } from './entry.ts'
  import { plainText } from './ask.ts'
  import { fetchConversation, readConversation, type Thread } from './conversation.ts'
  import { claudeApp, messageParts } from './workspace.ts'
  import ProviderMark from './ProviderMark.svelte'

  let { source, archiveId }: { source: SessionSource; archiveId?: string } = $props()
  let thread = $state.raw<Thread | null>(null)
  let excerpt = $state(false)
  let failed = $state(false)
  let missing = $state(false)
  let retry = $state(0)
  let log: HTMLDivElement
  let following = $state(true)
  const stamp = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })
  const changed = $derived(source.session()?.lead.lastAt)
  const connected = $derived(source.connected())
  const messages = $derived(thread?.messages ?? [])

  function latest() {
    log.scrollTop = log.scrollHeight
    following = true
  }

  $effect(() => {
    const sizes = new ResizeObserver(() => {
      if (following) latest()
    })
    sizes.observe(log)
    return () => sizes.disconnect()
  })

  $effect(() => {
    void changed
    void retry
    if (!connected) return
    const id = source.id
    const ended = archiveId
    let stale = false
    async function read() {
      const archived = ended ? () => fetchEntryAgent(ended, 'lead') : undefined
      const result = await readConversation(thread, after => fetchConversation(id, after), archived)
      if (stale) return
      failed = result.kind === 'failed'
      missing = result.kind === 'missing'
      if (result.kind !== 'thread') return
      excerpt = result.excerpt
      if (result.thread === thread) return
      thread = result.thread
      await tick()
      if (!stale && following) latest()
    }
    const timer = setTimeout(read, untrack(() => thread) ? 150 : 0)
    return () => { stale = true; clearTimeout(timer) }
  })
</script>

<div class="thread">
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (keyboard scrolling) -->
  <div class="messages" role="region" aria-label="Conversation" tabindex="0" bind:this={log}
    onscroll={() => following = log.scrollHeight - log.clientHeight - log.scrollTop < 48}>
    <div class="stream">
      {#if excerpt}
        <div class="note">This archive kept only the first prompt and final response.</div>
      {:else if thread?.earlier}
        <div class="note">Showing the most recent messages.</div>
      {/if}
      {#each messages as message}
        {@const mine = message.role === 'user'}
        <article class:mine>
          <div class="by">
            {#if !mine}<ProviderMark app={claudeApp} size={20} />{/if}
            <strong data-content>{mine ? 'You' : 'Claude Code'}</strong>
            {#if message.at}
              <time title={new Date(message.at).toLocaleString()} data-content>{stamp.format(message.at)}</time>
            {/if}
          </div>
          <div class="text" data-content>
            {#each messageParts(plainText(message.text)) as part}
              {#if part.kind === 'block'}<pre><code>{part.text}</code></pre>
              {:else if part.kind === 'code'}<code>{part.text}</code>
              {:else if part.kind === 'bold'}<strong>{part.text}</strong>
              {:else}{part.text}{/if}
            {/each}
          </div>
        </article>
      {:else}
        {#if missing && archiveId}
          <div class="note" role="status">Conn doesn’t have this conversation.</div>
        {:else if !failed}
          <div class="note" role="status">{thread || missing ? 'No messages recorded yet.' : connected ? 'Loading conversation…' : 'Waiting for Conn to reconnect…'}</div>
        {/if}
      {/each}
      {#if failed}
        <div class="note" role="alert">Couldn’t load the conversation. <button onclick={() => retry++}>Retry</button></div>
      {/if}
    </div>
  </div>
  {#if !following}
    <button class="latest" onclick={latest}>↓ Latest</button>
  {/if}
</div>

<style>
  .thread { position: relative; min-height: 0; flex: 1; }
  .messages { height: 100%; overflow: auto; overscroll-behavior: contain; scrollbar-width: thin; }
  .messages:focus-visible { outline: 2px solid var(--ac); outline-offset: -3px; }
  .stream { max-width: 74ch; margin: auto; display: grid; gap: 23px; padding: 24px clamp(16px, 4%, 52px); font-size: 15px; }
  article { min-width: 0; color: var(--tx); }
  .mine { justify-self: end; max-width: 88%; }
  .by { display: flex; align-items: center; gap: 8px; font-size: 13px; color: var(--role-lead); margin-bottom: 7px; }
  .by strong { color: var(--bright); }
  time, .note { color: var(--mu); font-size: 12px; }
  .mine .by { justify-content: flex-end; }
  .text { line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
  .mine .text { background: color-mix(in oklab, var(--ac) 10%, var(--panel)); border-radius: calc(1.6 * var(--radius)) 0 calc(1.6 * var(--radius)) calc(1.6 * var(--radius)); padding: 12px 16px; }
  code { font: .9em var(--font-mono), monospace; background: var(--sunk); border-radius: calc(.5 * var(--radius)); padding: 1px 4px; }
  pre { background: var(--sunk); overflow: auto; padding: 14px; border-radius: var(--radius); margin: 0; }
  pre code { padding: 0; }
  .note { text-align: center; padding: 10px; }
  button { color: var(--tx); border: 1px var(--border-style) var(--line2); border-radius: var(--radius); background: var(--raise); padding: 8px 12px; cursor: pointer; }
  .latest { position: absolute; bottom: 8px; left: 50%; transform: translateX(-50%); box-shadow: var(--lift); }
  @media (max-height: 850px) {
    .stream { font-size: 14px; gap: 16px; padding-block: 16px; }
    .mine .text { padding-block: 9px; }
  }
  @media (max-width: 640px) { .stream { font-size: 14px; gap: 18px; padding-block: 16px; } }
</style>
