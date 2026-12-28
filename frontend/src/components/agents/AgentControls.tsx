import { useState } from 'react'
import { Activity, AppWindow, ChevronDown, Clock, Database, Eye, Lock, PanelBottom, Radio, Send, Shield, SquareTerminal, FilePenLine } from 'lucide-react'
import { ContextMenu, type ContextMenuItem } from '@/components/ui/ContextMenu'
import type { SpaceAbilities, SpaceAgent } from '@/lib/agent-space-api'
import { FULL_MINUTES, profileLabel, type Say } from './agentUi'

interface Props {
  say: Say
  agent: SpaceAgent
  abilities: SpaceAbilities | null
  busy: boolean
  minutes: number
  mode: 'stay' | 'tab' | 'window' | null
  follow: (mode: string) => void
  pickProfile: (value: string) => void
  toggle: (group: string) => void
}

export function AgentControls({ say, agent, abilities, busy, minutes, mode, follow, pickProfile, toggle }: Props) {
  const [menu, setMenu] = useState<{ kind: 'permissions' | 'activity'; x: number; y: number } | null>(null)
  const open = (kind: 'permissions' | 'activity', button: HTMLButtonElement) => {
    const rect = button.getBoundingClientRect()
    setMenu({ kind, x: rect.left, y: rect.bottom + 5 })
  }
  const writable = agent.profile === 'write' || agent.profile === 'full'
  const enabled = (key: string) => writable && !agent.deny.includes(key)
  const profile = agent.profile === 'full' ? 'full:' + minutes : agent.profile
  const access = [profileLabel(agent.profile, say), agent.profile === 'full' && minutes + ' min', enabled('api') && 'API', enabled('kafka') && 'Kafka'].filter(Boolean).join(' · ')
  const permissions = say('Permessi', 'Permissions')
  const activity = say('Attività', 'Activity')
  const destinations: ContextMenuItem[] = [
    { id: 'stay', icon: SquareTerminal, label: say('Resta nel terminale', 'Stay in terminal') },
    { id: 'tab', icon: PanelBottom, label: say('Attività in scheda', 'Activity in tab') },
    { id: 'window', icon: AppWindow, label: say('Attività in finestra', 'Activity in window') },
  ]
  const items: ContextMenuItem[] = []
  if (menu?.kind === 'permissions') {
    for (const item of abilities?.profiles ?? []) {
      const label = profileLabel(item, say)
      if (item === 'full') {
        for (const time of FULL_MINUTES) {
          const id = 'full:' + time
          items.push({ id, label: label + ' · ' + time + ' min', icon: Clock, checked: profile === id })
        }
      } else {
        items.push({ id: item, label, icon: item === 'read' ? Eye : item === 'write' ? FilePenLine : Shield, checked: profile === item })
      }
    }
    const reason = say('Richiede scrittura o accesso completo', 'Requires write or full access')
    items.push(
      { id: 'api', label: say('Invia richieste API', 'Send API requests'), icon: Send, separatorBefore: true, checked: enabled('api'), disabled: !writable, disabledReason: reason },
      { id: 'kafka', label: say('Pubblica su Kafka', 'Publish to Kafka'), icon: Radio, checked: enabled('kafka'), disabled: !writable, disabledReason: reason },
      { id: 'db', label: say('Database · sola lettura', 'Database · read-only'), icon: Database, disabled: true },
    )
  }
  return (
    <div className="agent-options">
      <button type="button" aria-haspopup="menu" aria-expanded={menu?.kind === 'permissions'} aria-label={permissions}
        title={permissions + ' · ' + access} disabled={busy || !abilities} onClick={event => open('permissions', event.currentTarget)}>
        {writable ? <Shield size={14} /> : <Lock size={13} />}<span>{access}</span><ChevronDown size={12} />
      </button>
      {mode && <button type="button" aria-haspopup="menu" aria-expanded={menu?.kind === 'activity'} aria-label={say('Segui attività', 'Follow activity')}
        title={destinations.find(item => item.id === mode)?.label} onClick={event => open('activity', event.currentTarget)}>
        <Activity size={14} /><span>{mode === 'stay' ? activity : mode === 'tab' ? say('Scheda', 'Tab') : say('Finestra', 'Window')}</span><ChevronDown size={12} />
      </button>}
      {menu && <ContextMenu appearance="studio" compact x={menu.x} y={menu.y}
        items={menu.kind === 'permissions' ? items : destinations.map(item => ({ ...item, checked: item.id === mode }))}
        onClose={() => setMenu(null)} onSelect={id => {
          setMenu(null)
          if (menu.kind === 'activity') follow(id)
          else if (id === 'api' || id === 'kafka') toggle(id)
          else if (id !== profile && id !== 'db') pickProfile(id)
        }} />}
    </div>
  )
}
