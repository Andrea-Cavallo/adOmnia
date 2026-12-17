import { useState } from 'react'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useAppStore } from '@/stores/app'
import type { GoIDEExecution } from '@/lib/code-studio-api'
import { openExternal } from '@/lib/openExternal'
import { handOffOpenApiURL } from '@/lib/moduleHandoff'
import { QUARKUS_DEV_KEYS, isQuarkusDevCommand, quarkusDevLinks } from '@/lib/code-studio/quarkusDev'

/**
 * Comandi del Quarkus dev mode sopra la console Run: i tasti più usati (test continui, restart, live reload) arrivano
 * allo stdin del processo, e gli endpoint `/q/*` si aprono con un clic, OpenAPI dritto in API Docs.
 */
export function CodeStudioQuarkusDevBar({ execution, serverURL }: { execution: GoIDEExecution | null; serverURL?: string }) {
  const sendRunInput = useCodeStudioStore((state) => state.sendRunInput)
  const [sent, setSent] = useState('')
  if (!execution || execution.status !== 'running' || !isQuarkusDevCommand(execution.command)) return null
  const links = serverURL ? quarkusDevLinks(serverURL) : null
  const press = async (key: string, label: string) => {
    if (await sendRunInput(execution.id, `${key}\n`)) setSent(label)
  }
  const linkClass = 'rounded px-1.5 py-0.5 text-[11px] text-text-3 hover:bg-surface-3 hover:text-accent disabled:cursor-default disabled:opacity-50'
  return (
    <div role="toolbar" aria-label="Quarkus dev mode" className="flex h-8 shrink-0 items-center gap-1 overflow-x-auto border-b border-border-1 px-2">
      <span className="mr-1 text-[10.5px] font-semibold uppercase tracking-wide text-text-4">Quarkus dev</span>
      {QUARKUS_DEV_KEYS.map(({ key, label, title }) => (
        <button key={key} type="button" onClick={() => void press(key, label)} title={title} className="h-6 shrink-0 rounded-md border border-border-1 px-2 text-[11px] text-text-2 hover:border-accent hover:text-text-1">
          {label}
        </button>
      ))}
      {sent && <span className="truncate text-[10.5px] text-text-4" aria-live="polite">{sent}: key sent</span>}
      <span className="ml-auto flex shrink-0 items-center gap-0.5">
        <button type="button" disabled={!links} onClick={() => links && openExternal(links.devUi)} className={linkClass} title={links ? links.devUi : 'Waiting for the application to listen'}>Dev UI</button>
        <button type="button" disabled={!links} onClick={() => links && openExternal(links.health)} className={linkClass} title="SmallRye Health (needs quarkus-smallrye-health)">Health</button>
        <button type="button" disabled={!links} onClick={() => links && openExternal(links.swaggerUi)} className={linkClass} title="Swagger UI (needs quarkus-smallrye-openapi)">Swagger UI</button>
        <button
          type="button"
          disabled={!links}
          onClick={() => { if (links) { handOffOpenApiURL(links.openApi); useAppStore.getState().setActiveRail('apidocs') } }}
          className={linkClass}
          title="Import the live OpenAPI document (/q/openapi) into API Docs"
        >
          OpenAPI → API Docs
        </button>
      </span>
    </div>
  )
}
