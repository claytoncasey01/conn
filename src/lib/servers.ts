const MAX_SHOWN = 3

/** The first few servers as links, and how many are left out. */
export function serverLinks(ports: readonly number[] = []): { links: { port: number; url: string }[]; more: number } {
  const links = ports.slice(0, MAX_SHOWN).map(port => ({ port, url: `http://localhost:${port}` }))
  return { links, more: ports.length - links.length }
}
