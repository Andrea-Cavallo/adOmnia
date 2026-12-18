import { Call } from '@wailsio/runtime'

interface DragEndLike {
  clientX: number
  clientY: number
  dataTransfer: { dropEffect: string } | null
}

/**
 * True when a drag ended outside the app window with nothing inside accepting it: the user dropped the
 * item on the desktop (or another app). Chromium reports the release point, which is then off the page
 * (or 0,0 on some systems); a drop cancelled inside the window keeps inner coordinates.
 */
export function droppedOutsideWindow(event: DragEndLike, width = window.innerWidth, height = window.innerHeight): boolean {
  if (event.dataTransfer && event.dataTransfer.dropEffect !== 'none') return false
  const { clientX: x, clientY: y } = event
  return x <= 0 || y <= 0 || x >= width || y >= height
}

/** Writes an export on the user's Desktop (never overwriting) and returns its path. */
export function exportToDesktop(name: string, content: string): Promise<string> {
  return Call.ByName('main.App.ExportToDesktop', name, content) as Promise<string>
}
