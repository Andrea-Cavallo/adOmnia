import { Bird, CodeXml, Feather, Moon, Orbit, SquareTerminal, Wind, Zap, type LucideIcon } from 'lucide-react'
import type { AcpAgentId } from '@/lib/acpAgentCatalog'

export const ACP_AGENT_ICONS: Record<AcpAgentId, LucideIcon> = {
  opencode: SquareTerminal,
  vibe: Wind,
  gemini: Orbit,
  qwen: Zap,
  goose: Bird,
  kimi: Moon,
  codex: CodeXml,
  hermes: Feather,
}
