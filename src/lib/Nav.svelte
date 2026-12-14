<script lang="ts">
  import { href } from './router.svelte.ts'
  import { alerts, toggleAlerts } from './notify.svelte.ts'
  import { live } from './live.svelte.ts'
  import { badgeCount } from './reviewGroups.ts'
  import { seen } from './reviewSeen.svelte.ts'
  import { readyCount } from './myPrsBadge.ts'
  import ThemeMenu from './ThemeMenu.svelte'

  let { active }: { active: 'sessions' | 'work' | 'reviews' | 'myprs' | 'history' | 'settings' | 'themes' } = $props()
  let expanded = $state(false)
  const failed = $derived(live.snap?.history?.failed ?? 0)
  const unavailable = $derived(live.snap?.history?.error ?? null)

  const waiting = $derived(badgeCount(live.snap?.reviews, seen.map))

  const ready = $derived(readyCount(live.snap?.myPrs))

  const base = 'padding: 9px 13px; min-height: 44px; box-sizing: border-box; display: flex; align-items: center; border-radius: var(--radius); font-size: 13px; font-weight: 500; letter-spacing: var(--tracking); text-decoration: none'
  const idle = `${base}; color: var(--mu)`
  const on = `${base}; background: color-mix(in oklab, var(--ac) 12%, transparent); color: color-mix(in oklab, var(--ac) 60%, var(--bright)); font-weight: 600`
</script>

<nav aria-label="Screens" style="display: flex; flex-wrap: wrap; gap: 4px; flex: 1 1 300px">
  <button class="menu" aria-expanded={expanded} onclick={() => expanded = !expanded}>
    <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" stroke="currentColor" stroke-width="1.6"><path d="M1 3h14M1 8h14M1 13h14"/></svg>
    Screens
  </button>
  <div class="links" class:expanded>
  <a class="tabc cap" href={href.sessions()} aria-current={active === 'sessions' ? 'page' : undefined} style={active === 'sessions' ? on : idle}>Sessions</a>
  {#if live.snap?.openWork}<a class="tabc cap" href={href.work()} aria-current={active === 'work' ? 'page' : undefined} style={active === 'work' ? on : idle}>Open work</a>{/if}
  <a class="tabc" href={href.reviews()} aria-current={active === 'reviews' ? 'page' : undefined} style="{active === 'reviews' ? on : idle}; gap: 8px"><span class="cap">Reviews</span>{#if waiting > 0}<span title="{waiting} {waiting === 1 ? 'PR waits' : 'PRs wait'} for your review" aria-label="{waiting} {waiting === 1 ? 'PR waits' : 'PRs wait'} for your review" style="padding: 1px 7px; border-radius: calc(var(--radius) * 2.25); background: color-mix(in oklch, var(--role-lead) 18%, transparent); border: 1px var(--border-style) color-mix(in oklch, var(--role-lead) 50%, transparent); color: color-mix(in oklab, var(--role-lead) 65%, var(--bright)); font-size: 11px; letter-spacing: calc(var(--tracking) * 0.2857)">{waiting}</span>{/if}</a>
  <a class="tabc" href={href.myprs()} aria-current={active === 'myprs' ? 'page' : undefined} style="{active === 'myprs' ? on : idle}; gap: 8px"><span class="cap">My PRs</span>{#if ready > 0}<span title="{ready} {ready === 1 ? 'PR needs' : 'PRs need'} you: a Slack draft to post or copy" aria-label="{ready} {ready === 1 ? 'PR needs' : 'PRs need'} you: a Slack draft to post or copy" style="padding: 1px 7px; border-radius: calc(var(--radius) * 2.25); background: color-mix(in oklch, var(--ok) 16%, transparent); border: 1px var(--border-style) color-mix(in oklch, var(--ok) 50%, transparent); color: color-mix(in oklab, var(--ok) 50%, var(--bright)); font-size: 11px; letter-spacing: calc(var(--tracking) * 0.2857)">{ready}</span>{/if}</a>
  <a class="tabc" href={href.history()} aria-current={active === 'history' ? 'page' : undefined} style="{active === 'history' ? on : idle}; gap: 8px"><span class="cap">History</span>{#if unavailable}<span title="HISTORY UNAVAILABLE: {unavailable}" aria-label="History unavailable: {unavailable}" style="color: color-mix(in oklab, var(--bad) 70%, var(--bright))" class="cap">⚠ Unavailable</span>{:else if failed > 0}<span title="{failed} {failed === 1 ? 'session' : 'sessions'} could not be saved to History" aria-label="{failed} {failed === 1 ? 'session' : 'sessions'} could not be saved to History" style="color: var(--warn)">⚠ {failed}</span>{/if}</a>
  <a class="tabc cap" href={href.settings()} aria-current={active === 'settings' ? 'page' : undefined} style={active === 'settings' ? on : idle}>Settings</a>
  </div>
  {#if alerts.supported}
    <button
      type="button"
      onclick={toggleAlerts}
      disabled={alerts.blocked}
      aria-pressed={alerts.enabled}
      title={alerts.blocked ? 'Notifications cannot be turned on here: Settings says why and what to do' : alerts.where === 'app' ? 'Pop up a notification when a session needs input or finishes while Conn is not in front' : 'Pop up a notification when a session needs input or finishes while this tab is in the background'}
      style="{base}; margin-left: auto; font: inherit; font-size: 12px; cursor: {alerts.blocked ? 'not-allowed' : 'pointer'}; background: {alerts.enabled ? 'color-mix(in oklch, var(--warn) 10%, transparent)' : 'transparent'}; border: 1px var(--border-style) {alerts.enabled ? 'color-mix(in oklch, var(--warn) 50%, transparent)' : 'color-mix(in oklch, var(--edge) 18%, transparent)'}; color: {alerts.enabled ? 'color-mix(in oklab, var(--warn) 60%, var(--bright))' : 'var(--mu)'}; opacity: {alerts.blocked ? 0.5 : 1}"
     class="cap">{alerts.blocked ? 'Alerts blocked' : alerts.enabled ? '🔔 Alerts on' : 'Alerts off'}</button>
  {/if}
  <ThemeMenu />
</nav>

<style>
  .menu { display: none; }
  .links { display: contents; }
  .links a:hover { color: var(--tx); }
  @media (max-width: 940px) {
    .menu {
      display: flex; align-items: center; gap: 8px; min-height: 44px; padding: 0 12px;
      border-radius: var(--radius); border: 1px var(--border-style) var(--line2);
      color: var(--tx); background: var(--panel); cursor: pointer;
    }
    .links { display: none; }
    .links.expanded { display: flex; flex-wrap: wrap; flex-basis: 100%; order: 1; }
  }
</style>
