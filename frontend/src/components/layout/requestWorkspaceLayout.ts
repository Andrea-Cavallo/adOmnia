import { type HttpMethod } from '@/lib/types'

// ─── Resizable divider between Composer (left) and ResponsePanel (right) ─────

export const COMPOSER_WIDTH_KEY = 'adomnia.composerWidth'

export const COMPOSER_HEIGHT_KEY = 'adomnia.composerHeight'

export const REQUEST_RESPONSE_LAYOUT_KEY = 'adomnia.requestResponseLayout'

export const COMPOSER_WIDTH_MIN  = 280

export const COMPOSER_HEIGHT_MIN = 240

export type RequestResponseLayout = 'horizontal' | 'vertical'

export function composerWidthMaxRatio(): number {
  if (window.innerWidth < 1180) return 0.60
  if (window.innerWidth < 1440) return 0.66
  return 0.74
}

export const METHODS: HttpMethod[] = ['GET', 'QUERY', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS', 'CONNECT', 'TRACE']

export const METHOD_COLORS: Record<HttpMethod, string> = {
  GET: 'text-method-get',
  QUERY: 'text-info',
  POST: 'text-method-post',
  PUT: 'text-method-put',
  PATCH: 'text-method-patch',
  DELETE: 'text-method-delete',
  HEAD: 'text-method-head',
  OPTIONS: 'text-method-head',
  CONNECT: 'text-warning',
  TRACE: 'text-info',
  WS: 'text-info',
  GRPC: 'text-method-patch',
  SOAP: 'text-method-post',
}

export function clampComposerWidth(w: number): number {
  return Math.max(COMPOSER_WIDTH_MIN, Math.min(w, Math.round(window.innerWidth * composerWidthMaxRatio())))
}

export function clampComposerHeight(h: number): number {
  return Math.max(COMPOSER_HEIGHT_MIN, Math.min(h, Math.round(window.innerHeight * 0.68)))
}

export function loadComposerWidth(): number | null {
  try {
    const stored = localStorage.getItem(COMPOSER_WIDTH_KEY)
    if (stored && Number.isFinite(Number(stored))) return clampComposerWidth(Number(stored))
  } catch { /* ignore */ }
  return null
}

export function loadComposerHeight(): number {
  try {
    const stored = localStorage.getItem(COMPOSER_HEIGHT_KEY)
    if (stored) return clampComposerHeight(Number.parseInt(stored, 10))
  } catch { /* ignore */ }
  return clampComposerHeight(Math.round(window.innerHeight * 0.52))
}

export function loadRequestResponseLayout(): RequestResponseLayout {
  try {
    return localStorage.getItem(REQUEST_RESPONSE_LAYOUT_KEY) === 'vertical' ? 'vertical' : 'horizontal'
  } catch {
    return 'horizontal'
  }
}
