import * as Setup from '../../bindings/github.com/Andrea-Cavallo/adOmnia/mcpsetup'
import type { Overview, Status, Step } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/mcpsetup/models'

export type { Overview, Status, Step }
export const mcpSetup = Setup

const OPEN = 'adomnia:open-mcp-setup'

/** Opens the guide from anywhere: McpSetupDialog is mounted once by App. */
export const openMcpSetup = () => document.dispatchEvent(new CustomEvent(OPEN))

export function onOpenMcpSetup(callback: () => void): () => void {
  document.addEventListener(OPEN, callback)
  return () => document.removeEventListener(OPEN, callback)
}
