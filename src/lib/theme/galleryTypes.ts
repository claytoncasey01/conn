import type { ThemeManifest } from './types.ts'

export interface IndexEntry {
  id: string
  name: string
  author: string
  version: string
  description: string
  commit: string
  sha256: string
  files?: string[]
  manifest: ThemeManifest
}

export type GalleryAnswer = { enabled: boolean; repo: string | null; checkedAt?: number; themes: IndexEntry[]; dropped?: number; error?: string }
