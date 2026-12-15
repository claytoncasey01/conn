<script lang="ts">
  import { claudeApp } from './workspace.ts'
  let { app, size = 18 }: { app: string; size?: number } = $props()
</script>

<svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round">
  {#if app === claudeApp}
    {#each Array(12) as _, i}
      <path transform="rotate({i * 30} 12 12)" d="M12 12 11 2.5" />
    {/each}
  {:else if app === 'opencode'}
    <path d="M4 3h16v18H4z" stroke-linejoin="miter" />
    <path fill="currentColor" stroke="none" d="M8 7h8v10H8z" />
  {:else if app === 'codex'}
    <path d="m7 5-5 7 5 7m10-14 5 7-5 7M9 15h5" />
  {:else if app === 'antigravity'}
    <path d="M2 19C8 19 8 5 12 5s4 14 10 14" />
  {:else}
    <path d="M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z" />
  {/if}
</svg>

<style>
  svg { flex: none; }
</style>
