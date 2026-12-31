<script lang="ts">
  import OpenInRex from './OpenInRex.svelte'
  import { live } from './live.svelte.ts'
  import { liveSource } from './source.svelte.ts'
  import { href } from './router.svelte.ts'
  import { COST_NOTE, ago, modelName, usd } from './format.ts'
  import { sessionFilter } from './sessionFilter.svelte.ts'
  import { chosen, dot, identity, known, provider, providerApp, status, title, type Row, type Drafts } from './workspace.ts'
  import { endedHosted } from './endedRow.ts'
  import { notLinked, NOT_LINKED, NOT_LINKED_WHY } from './hostedLink.ts'
  import { terminalPanel, toggleTerminal } from './terminalPanel.svelte.ts'
  import { interruptOnRow } from './interrupt.ts'
  import Conversation from './Conversation.svelte'
  import Composer from './Composer.svelte'
  import AskPanel from './AskPanel.svelte'
  import ProviderMark from './ProviderMark.svelte'
  import StopSession from './StopSession.svelte'
  import JumpButton from './JumpButton.svelte'
  import ServerLinks from './ServerLinks.svelte'
  import { inTerminalApp } from './jump.ts'
  import InterruptButton from './InterruptButton.svelte'

  let { rows, all, drafts }: { rows: Row[]; all: Row[]; drafts: Drafts } = $props()
  const current = $derived(rows.find(row => row.id === sessionFilter.started) ?? chosen(rows, sessionFilter.selected))
  $effect(() => {
    if (!current) return
    const starting = current.id === sessionFilter.started
    if (starting || !known(all, sessionFilter.selected)) sessionFilter.selected = identity(current)
    if (starting && 'sessionId' in current && current.sessionId) sessionFilter.started = ''
  })
</script>

{#snippet state(row: Row)}
  <span class="state" data-content><span class="led" style:background={dot(row)}></span>{status(row)}</span>
{/snippet}

<div class="workspace surf">
  <section aria-label="Session list" class="rail">
    <div class="search">
      <svg width="17" height="17" viewBox="0 0 20 20" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="8" cy="8" r="5.7"/><path d="m12 12 5 5"/></svg>
      <input type="search" placeholder="Find a session…" aria-label="Find a session" bind:value={sessionFilter.query} />
    </div>
    <div class="list">
      {#each rows as row (identity(row))}
        <button class="item" aria-pressed={current === row} onclick={() => { sessionFilter.started = ''; sessionFilter.selected = identity(row) }}>
          <span class="line">
            <strong data-content title={title(row)}>{title(row)}</strong>
            {@render state(row)}
          </span>
          <span class="provider" data-content>
            <ProviderMark app={providerApp(row)} size={15}/>{provider(row)}
            {#if row.repo || row.project}<span class="path">{row.repo ?? row.project}</span>{/if}
          </span>
          <span class="activity" data-content>{row.waitingFor || row.activity || row.cwd}</span>
        </button>
      {:else}
        <p>No matching sessions.</p>
      {/each}
    </div>
  </section>
  {#if current}
    {#key identity(current)}
      <section class="detail" aria-label={title(current)}>
        <div class="top">
          <div class="name">
            <div class="line">
              <h2 data-content title={title(current)}>{title(current)}</h2>
              {@render state(current)}
            </div>
            <div class="meta" data-content>
              <span class="provider"><ProviderMark app={providerApp(current)} size={16}/>{provider(current)}</span>
              {#if 'model' in current && current.model}<span>{modelName(current.model)}</span>{/if}
              {#if 'branch' in current && current.branch}<span class="branch" title={current.cwd}>⎇ {current.branch}</span>{/if}
              {#if !('tool' in current)}<ServerLinks ports={current.servers} />{/if}
            </div>
          </div>
          {#if !('tool' in current)}
            <div class="actions">
              <a href={href.overview(current.id)}>Overview</a>
              {#if current.hosted}
                {@const id = current.id}
                <button onclick={() => toggleTerminal(id)} aria-pressed={terminalPanel.open === id}>Terminal</button>
                {#if interruptOnRow(current)}<InterruptButton {id} compact />{/if}
              {/if}
              {#if inTerminalApp(current)}
                <JumpButton id={current.id} name={current.name} />
              {/if}
              <StopSession id={current.id} name={current.name} busy={current.status !== 'idle'} compact ended={endedHosted(current)} />
            </div>
          {/if}
        </div>
        {#if 'tool' in current}
          <div class="rex">
            <ProviderMark app={providerApp(current)} size={32} />
            <h3 data-content>{current.waitingFor || current.activity || status(current)}</h3>
            {#if current.waitingFor && current.activity}<p data-content>{current.activity}</p>{/if}
            <code>{current.cwd}</code>
            <p data-content>Updated {ago(current.updatedAt, live.now)}</p>
            <p data-content>Rex shares terminal status only. Continue in {provider(current)} to read the conversation or reply.</p>
            <OpenInRex row={current} />
          </div>
        {:else if notLinked(current)}
          <div class="rex"><h3 data-content>{NOT_LINKED}</h3><p data-content>{NOT_LINKED_WHY}</p></div>
        {:else if !current.sessionId && endedHosted(current)}
          <p>This session ended without a transcript.</p>
        {:else}
          {@const ended = endedHosted(current)}
          <Conversation source={liveSource(current.id)} archiveId={ended ? current.sessionId : undefined} />
          <div class="activity-line" data-content>
            {#if current.status === 'busy'}<span class="activity">{current.activity || 'Working…'}</span>{/if}
            <a href={ended ? href.entryAgent(current.sessionId, 'lead') : href.agent(current.id, 'lead')}>{current.leadCalls} tool calls</a>
            <a href={ended ? href.entry(current.sessionId) : href.overview(current.id)}>{current.agentsRunning} agents running</a>
            <span title={COST_NOTE}>~{usd(current.costUsd)}{current.costPartial ? '+' : ''}</span>
          </div>
          {#if endedHosted(current)}
            <p>Session ended. <a href={href.entry(current.sessionId)}>Open history</a></p>
          {:else if !live.connected}
            <p role="status">Replies paused until Conn reconnects.</p>
          {:else if current.ask || current.status === 'waiting'}
            <div class="prompt"><AskPanel session={current} via={null} agentName={current.name} /></div>
          {:else if current.canReply}
            <Composer session={current} {drafts} />
          {:else}
            <p>Read only. Reply in the terminal where you started Claude Code.</p>
          {/if}
        {/if}
      </section>
    {/key}
  {:else}
    <div class="rex"><h3>No matches</h3><p>Try a different name, repository or branch.</p></div>
  {/if}
</div>

<style>
  .workspace {
    --wash: var(--panel); --rim: var(--line2); --r: calc(var(--radius) * 1.6);
    min-height: 490px; flex: 1; overflow: hidden; display: grid;
    grid-template-columns: clamp(288px, 27%, 395px) minmax(0, 1fr); grid-template-rows: minmax(0, 1fr);
  }
  .rail, .detail { display: flex; flex-direction: column; min-height: 0; min-width: 0; }
  .rail { background: color-mix(in oklab, var(--bg) 58%, transparent); border-right: 1px var(--border-style) var(--line); }
  .search, .item, .provider, .line, .state, .top, .actions, .meta, .activity-line { display: flex; align-items: center; gap: 8px; }
  .search { color: var(--mu); margin: 16px; padding: 0 12px; background: var(--panel); border: 1px var(--border-style) var(--line2); border-radius: var(--radius); }
  .search:focus-within { border-color: var(--ac); }
  input { flex: 1; min-width: 0; padding: 0; height: 36px; background: transparent; color: var(--tx); border: 0; }
  input::placeholder { color: var(--mu); }
  .list { overflow: auto; scrollbar-width: thin; padding: 0 8px 10px; }
  .item {
    width: 100%; box-sizing: border-box; flex-direction: column; align-items: stretch; cursor: pointer;
    background: none; text-align: left; border: 1px solid transparent; color: var(--tx);
    padding: 14px; border-radius: var(--radius); margin-bottom: 3px;
  }
  .item:hover { background: var(--hover); }
  .item:focus-visible { outline-offset: -2px; }
  .item[aria-pressed=true] { background: color-mix(in oklab, var(--ac) 9%, transparent); border-color: color-mix(in oklab, var(--ac) 40%, transparent); box-shadow: inset 3px 0 var(--ac); }
  .line { justify-content: space-between; }
  .state { flex: none; gap: 6px; color: var(--tx); font-size: 12px; }
  .led { width: 8px; height: 8px; }
  .item strong, .path, .activity, h2, .branch { white-space: nowrap; text-overflow: ellipsis; overflow: hidden; }
  .item strong { font-size: 15px; font-weight: 600; }
  .provider, .activity, .meta, .activity-line { color: var(--mu); font-size: 12px; }
  .provider { gap: 6px; white-space: nowrap; }
  .provider :global(svg) { color: var(--tx); }
  .path { border-left: 1px solid var(--line2); padding-left: 8px; margin-left: 3px; }
  .activity { font-size: 13px; }
  .top { padding: 18px 22px; gap: 12px; justify-content: space-between; flex-wrap: wrap; border-bottom: 1px var(--border-style) var(--line); }
  .name { min-width: 0; max-width: 100%; flex: 1 1 280px; }
  .name .line { justify-content: flex-start; gap: 14px; }
  h2 { margin: 0; color: var(--bright); font-size: 20px; line-height: 1.3; font-weight: 600; }
  .meta { gap: 12px; margin-top: 6px; flex-wrap: wrap; }
  .branch { font-family: var(--font-mono), monospace; }
  .actions, .activity-line { flex-wrap: wrap; overflow-wrap: anywhere; }
  .actions a, .actions button { padding: 8px 12px; font-size: 12px; color: var(--tx); background: transparent; text-decoration: none; border: 1px var(--border-style) var(--line2); border-radius: var(--radius); cursor: pointer; }
  .actions :global(button) { box-sizing: border-box; min-height: 32px; }
  .actions a:hover, .actions button:hover, .actions button[aria-pressed=true] { background: var(--ac-soft); }
  .activity-line { padding: 10px 24px; gap: 14px; }
  .activity-line .activity { flex: 1 1 140px; }
  .activity-line a { text-decoration: none; color: inherit; }
  .activity-line a:hover { text-decoration: underline; }
  .prompt { max-height: 55%; overflow: auto; padding: 0 16px 16px; }
  .rex { margin: auto; text-align: center; padding: 28px; max-width: 52ch; line-height: 1.6; overflow-wrap: anywhere; overflow: auto; max-height: 100%; box-sizing: border-box; }
  h3 { margin: 10px 0; font-size: 20px; }
  p { color: var(--mu); margin: 16px 0; }
  .detail > p, .list p { padding: 0 20px; }
  a { color: var(--ac); }
  @media (max-height: 850px) {
    .item { padding: 11px 12px; gap: 6px; }
    .top { padding-block: 12px; }
  }
  @media (max-width: 940px) {
    .workspace { grid-template-columns: minmax(220px, 32%) minmax(0, 1fr); }
    .top { padding: 10px 14px; gap: 8px; }
    .actions { gap: 5px; }
    .actions a, .actions button { padding: 7px 9px; }
    .item { padding: 9px; }
  }
  @media (max-height: 700px) {
    .workspace { min-height: 310px; }
    .activity-line { padding-block: 6px; }
    .top { padding: 8px 12px; }
    h2 { font-size: 16px; }
    .meta { gap: 8px; margin-top: 3px; }
    .prompt { max-height: 46%; }
  }
  @media (max-width: 700px) {
    .workspace { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); min-height: 680px; }
    .rail { border-right: 0; border-bottom: 1px solid var(--line); }
    .search { margin: 8px; }
    .list { display: flex; gap: 6px; padding: 0 8px 6px; }
    .item { width: min(260px, 94%); flex: none; padding: 10px; gap: 4px; }
    .item .activity { display: none; }
    .top { padding: 12px; }
  }
</style>
