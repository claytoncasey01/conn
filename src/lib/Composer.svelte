<script lang="ts">
  import { tick } from 'svelte'
  import { live, maxReplyUnits, replySession } from './live.svelte.ts'
  import type { SessionDetail } from './types.ts'
  import { identity, type Drafts } from './workspace.ts'

  let { session, drafts }: {
    session: SessionDetail
    drafts: Drafts
  } = $props()
  const key = $derived(identity(session))
  const draft = $derived(drafts[key])
  const disabled = $derived(!live.connected || draft?.sending || !draft?.text.trim())
  let field: HTMLTextAreaElement

  function edit(value: string) {
    drafts[key] = { text: value, sending: false, notice: '', error: '' }
  }

  async function send(event: Event) {
    event.preventDefault()
    if (disabled || !session.canReply) return
    const current = draft
    current.sending = true
    current.error = ''
    const result = await replySession(session.id, current.text)
    current.sending = false
    if (result.ok) {
      current.text = ''
      current.notice = 'Sent'
    } else {
      current.error = result.error ?? 'Couldn’t send your message.'
    }
    await tick()
    if (field?.isConnected && document.activeElement === document.body) field.focus()
  }

  function enter(event: KeyboardEvent) {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) void send(event)
  }
</script>

<form onsubmit={send}>
  <textarea bind:this={field} value={draft?.text ?? ''} oninput={e => edit(e.currentTarget.value)}
    onkeydown={enter} rows="2" maxlength={maxReplyUnits} disabled={draft?.sending || !live.connected}
    placeholder="Message Claude Code…" aria-label="Message to {session.name}"></textarea>
  <div class="actions">
    {#if draft?.error}
      <span role="alert" data-content>{draft.error}</span>
    {:else}
      <span role="status" data-content>{!live.connected ? 'Reconnecting…' : draft?.notice || 'Shift + Enter for a new line'}</span>
    {/if}
    <button type="submit" {disabled}>
      <span data-content>{draft?.sending ? 'Sending…' : 'Send'}</span>
      <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"><path d="M8 14V2m-5 5 5-5 5 5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>
    </button>
  </div>
</form>

<style>
  form { margin: 0 20px 18px; padding: 13px 14px 10px; background: var(--raise); border: 1px var(--border-style) var(--line2); border-radius: calc(var(--radius) * 1.5); }
  form:focus-within { border-color: var(--ac); box-shadow: 0 0 0 3px var(--ac-soft); }
  textarea { display: block; border: 0; resize: none; padding: 0; width: 100%; outline: none; background: transparent; font: inherit; font-size: 15px; line-height: 1.45; color: var(--tx); field-sizing: content; min-height: 42px; max-height: 16vh; }
  textarea::placeholder { color: var(--mu); }
  .actions, button { display: flex; align-items: center; gap: 8px; }
  .actions { justify-content: space-between; color: var(--mu); font-size: 12px; overflow-wrap: anywhere; }
  button { flex: none; background: var(--ac); color: var(--onac); font-size: 13px; font-weight: 600; padding: 0 14px; min-height: 36px; border: none; border-radius: var(--radius); cursor: pointer; }
  button:disabled { cursor: default; opacity: .65; }
  [role=alert] { color: var(--bad); }
  @media (max-height: 700px) {
    form { display: flex; align-items: center; gap: 10px; padding: 6px 8px 6px 12px; margin: 0 12px 10px; }
    textarea { min-height: 24px; font-size: 14px; }
    .actions { flex: none; max-width: 55%; }
    [role=status] { display: none; }
  }
  @media (max-width: 640px) { form { margin: 0 10px 10px; } textarea { font-size: 16px; } button { min-height: 44px; } }
</style>
