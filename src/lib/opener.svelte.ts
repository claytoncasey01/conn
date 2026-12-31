import { live, type Opened } from './live.svelte.ts'

/** A button that brings a terminal to the front: one request at a time, and what came of the last. */
export function opener(request: () => Promise<Opened>) {
  let opening = $state(false)
  let result = $state<Opened | null>(null)

  return {
    get opening() { return opening },
    get disabled() { return opening || !live.connected },
    get result() { return result },
    async open(): Promise<void> {
      if (opening || !live.connected) return
      opening = true
      result = null
      result = await request()
      opening = false
    },
  }
}
