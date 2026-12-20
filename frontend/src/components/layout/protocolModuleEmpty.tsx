import { type Tab } from '@/lib/types'
import { useUiTranslation, type UiMessage } from '@/lib/uiI18n'
import { openWebSocketTab } from '@/lib/websocket/openWebSocketTab'
import { PROTOCOL_MODULES, moduleOfRequest, type ProtocolModule } from '@/lib/protocolModules'
import { openGrpcTab } from '@/lib/grpc/openGrpcTab'

/** A tab of the visible module: its own kind in WebSocket or gRPC, everything else (and tool tabs) in the API workspace. */
export function inProtocolModule(tab: Tab, module: ProtocolModule | null): boolean {
  return module ? !tab.tool && moduleOfRequest(tab.request) === module : !!tab.tool || moduleOfRequest(tab.request) === null
}

export function openModuleTab(module: ProtocolModule): void {
  if (module === 'websocket') openWebSocketTab()
  else openGrpcTab()
}

export const MODULE_EMPTY: Record<ProtocolModule, { title: string; hint: string }> = {
  websocket: { title: 'No WebSocket connection open', hint: 'Open one from the sidebar on the left or start a new connection.' },
  grpc: { title: 'No gRPC call open', hint: 'Open one from the sidebar, or start a new call: server reflection, .proto files or a protoset.' },
}

/** The empty module: what it holds and how to start. */
export function ProtocolModuleEmpty({ module }: { module: ProtocolModule }) {
  const tr = useUiTranslation()
  const copy = MODULE_EMPTY[module]
  return (
    <div className="flex-1 flex flex-col items-center justify-center gap-3 bg-surface-0 select-none">
      <p className="text-[13px] font-medium text-text-3">{tr(copy.title as UiMessage)}</p>
      <p className="max-w-sm text-center text-[11px] text-text-4">{tr(copy.hint as UiMessage)}</p>
      <button type="button" onClick={() => openModuleTab(module)} className="rounded-md bg-accent px-3 py-1.5 text-xs font-semibold text-white transition-colors hover:bg-accent-hover">
        {PROTOCOL_MODULES[module].newLabel}
      </button>
    </div>
  )
}
