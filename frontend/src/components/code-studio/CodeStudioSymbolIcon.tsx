import { Box, Component, Dot, Hash, Package, Parentheses, Tag, Type, Variable, type LucideIcon } from 'lucide-react'
import { SYMBOL_KIND } from './codeStudioSymbols'

interface CodeStudioSymbolIconProps {
  /** SymbolKind LSP (1-based). */
  kind: number
  size?: number
}

interface SymbolGlyph {
  Icon: LucideIcon
  tone: string
}

const PACKAGE_KINDS = new Set([2, 3, 4])

/** Glifo a linea e colore semantico del simbolo: niente box né lettere, come il resto delle icone di adOmnia. */
function glyphFor(kind: number): SymbolGlyph {
  switch (kind) {
    case SYMBOL_KIND.constant: return { Icon: Hash, tone: 'text-accent' }
    case SYMBOL_KIND.variable: return { Icon: Variable, tone: 'text-warning' }
    case SYMBOL_KIND.struct: case SYMBOL_KIND.class: return { Icon: Box, tone: 'text-info' }
    case SYMBOL_KIND.interface: return { Icon: Component, tone: 'text-success' }
    case SYMBOL_KIND.typeParameter: return { Icon: Type, tone: 'text-info' }
    case SYMBOL_KIND.function: case SYMBOL_KIND.constructor: return { Icon: Parentheses, tone: 'text-accent' }
    case SYMBOL_KIND.method: return { Icon: Parentheses, tone: 'text-info' }
    case SYMBOL_KIND.field: case SYMBOL_KIND.property: return { Icon: Tag, tone: 'text-text-3' }
    default: return PACKAGE_KINDS.has(kind) ? { Icon: Package, tone: 'text-text-3' } : { Icon: Dot, tone: 'text-text-4' }
  }
}

/** Icona coerente per i SymbolKind LSP, in Structure, breadcrumb e ricerche. */
export function CodeStudioSymbolIcon({ kind, size = 11 }: CodeStudioSymbolIconProps) {
  const { Icon, tone } = glyphFor(kind)
  return <Icon aria-hidden="true" size={size + 2} strokeWidth={1.75} className={`shrink-0 ${tone}`} />
}
