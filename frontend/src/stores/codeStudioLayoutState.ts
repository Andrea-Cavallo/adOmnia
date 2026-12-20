import { DEFAULT_PANE_SIZES, MIN_PANE_HEIGHT, MIN_PANE_WIDTH } from '@/lib/codeStudioLayout'
import type { GoIDELayout } from './codeStudioTypes'

export const LAYOUT_KEY = 'adomnia.codestudio.layout.v1'

export const DEFAULT_LAYOUT: GoIDELayout = {
  ...DEFAULT_PANE_SIZES,
  projectOpen: true,
  structureOpen: true,
  bottomOpen: true,
}

/** Un layout salvato su un monitor grande non deve produrre pannelli più larghi della finestra attuale. */
export function clampPane(value: number, min: number, viewport: number | undefined, ratio: number): number {
  const max = viewport && viewport > 0 ? Math.max(min, Math.floor(viewport * ratio)) : Infinity
  return Math.min(max, Math.max(min, value))
}

export function loadLayout(): GoIDELayout {
  try {
    const raw = localStorage.getItem(LAYOUT_KEY)
    if (!raw) return DEFAULT_LAYOUT
    const parsed = JSON.parse(raw) as Partial<GoIDELayout>
    return {
      projectWidth: clampPane(parsed.projectWidth ?? DEFAULT_LAYOUT.projectWidth, MIN_PANE_WIDTH, globalThis.innerWidth, 0.5),
      structureWidth: clampPane(parsed.structureWidth ?? DEFAULT_LAYOUT.structureWidth, MIN_PANE_WIDTH, globalThis.innerWidth, 0.5),
      bottomHeight: clampPane(parsed.bottomHeight ?? DEFAULT_LAYOUT.bottomHeight, MIN_PANE_HEIGHT, globalThis.innerHeight, 0.7),
      // Il pannello Files si apre sempre all'avvio: con un progetto aperto i file devono vedersi subito.
      projectOpen: true,
      structureOpen: parsed.structureOpen ?? true,
      bottomOpen: parsed.bottomOpen ?? true,
    }
  } catch {
    return DEFAULT_LAYOUT
  }
}
