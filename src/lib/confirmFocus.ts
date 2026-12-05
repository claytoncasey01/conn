export type Tone = 'red' | 'green' | 'cyan'

export const firstFocus = (tone: Tone): 'confirm' | 'cancel' => (tone === 'red' ? 'cancel' : 'confirm')

export const adrift = (active: Element | null, body: Element | null, root: { contains(n: Node): boolean } | null | undefined): boolean =>
  !active || active === body || (!!root && root.contains(active))
