import { localSessions } from '@/lib/code-studio/remoteSession'
import { panelIntent } from './panelIntent'
import { lazy, Suspense, useEffect, useMemo, useState, type CSSProperties } from 'react'
import { validAccent } from '@/lib/accentPalette'
import { DEFAULT_SIGNAL_COLOR } from '@/components/settings/AccentColorSetting'
import { ArrowUpRight, MapPin, FileText } from 'lucide-react'
import { isFeatureVisible } from '@/lib/featureRegistry'
import { minuteAlignedTimeout } from '@/lib/visiblePolling'
import { loadRecentFiles, timeAgo, type RecentFile } from '@/lib/recentFiles'
import { recentRequests, type RecentRequest } from '@/lib/recentRequests'
import { useAppStore, type RailItem } from '@/stores/app'
import { useSettingsStore } from '@/stores/settings'
import { useTabsStore } from '@/stores/tabs'
import { useUiTranslation, type UiMessage } from '@/lib/uiI18n'
import { useTranslationLanguage } from '@/lib/lazyTranslations'
import '@fontsource/doto/latin-800.css'
import '@fontsource/geist-mono/latin-400.css'
import { loadHubPhrase } from './hubPhrases'
import { HubOverview } from './HubOverview'
import { HubAgentSection } from './HubAgentSection'
import { HubTeamWorkspace } from './HubTeamWorkspace'
import { DotMatrixWave } from './DotMatrixWave'
import './WelcomePanel.css'
import codeMark from './assets/hub/module-code.png'
import apiMark from './assets/hub/module-api.png'
import databaseMark from './assets/hub/module-database.png'
import messagingMark from './assets/hub/module-messaging.png'

// Code Studio stays lazy: the file icon set loads only when the Hub shows a recent file.
const FileIcon = lazy(() => import('@/components/code-studio/CodeStudioFileIcon').then((module) => ({ default: module.CodeStudioFileIcon })))

// Start actions on the Hub page; the sidebar reads the full rail registry.
// Module marks are alpha masks, painted with the Hub ink (API Core with the signal colour).
const START_ACTIONS: ReadonlyArray<{ id: RailItem; label: string; mark: string; description: [string, string] }> = [
  { id: 'codestudio', label: 'Code Studio', mark: codeMark, description: ['Build, run and ship code', 'Compila ed esegui il codice'] },
  { id: 'collections', label: 'API Core', mark: apiMark, description: ['Design, test and manage APIs', 'Progetta e testa le API'] },
  { id: 'database', label: 'Database', mark: databaseMark, description: ['Explore and manage data', 'Esplora e gestisci i dati'] },
  { id: 'broker', label: 'Messaging', mark: messagingMark, description: ['Queues, events and real time', 'Code ed eventi in tempo reale'] },
]
const RECENT_ROWS = 5

function useNow() {
  const [now, setNow] = useState(() => new Date())
  // Solo ore e minuti: il tick è allineato al cambio di minuto.
  useEffect(() => minuteAlignedTimeout(() => setNow(new Date())), [])
  return now
}

function zoneLabel(now: Date, language: string) {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone ?? ''
  const city = zone.split('/').pop()?.replace(/_/g, ' ') ?? ''
  const short = new Intl.DateTimeFormat(undefined, { timeZoneName: 'short' }).formatToParts(now).find((part) => part.type === 'timeZoneName')?.value ?? ''
  return [language === 'it' && city === 'Rome' ? 'Roma' : city, short].filter(Boolean)
}

/** Riapre il progetto del file (se serve) e il file stesso in Code Studio. */
async function openRecentFile(file: RecentFile) {
  useAppStore.getState().setActiveRail('codestudio')
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const studio = useCodeStudioStore.getState()
  const session = localSessions(studio.sessions).find((item) => item.project.rootPath === file.projectRoot)
  if (session) await studio.selectSession(session.id)
  else await studio.openProject(file.projectRoot)
  await useCodeStudioStore.getState().openDocument(file.relativePath)
}

/** Riapre una richiesta salvata dalla history e porta all'API client. */
function openRecentRequest(entry: RecentRequest) {
  useTabsStore.getState().openHistoryEntry(entry.id)
  useAppStore.getState().setActiveRail('collections')
}

export function WelcomePanel() {
  const tr = useUiTranslation()
  const t = (text: string) => tr(text as UiMessage) || text
  const open = useAppStore((state) => state.setActiveRail)
  const now = useNow()
  const [phrase] = useState(loadHubPhrase)
  const [recent] = useState(loadRecentFiles)
  const history = useTabsStore((state) => state.responseHistory)
  const requests = useMemo(() => recentRequests(history, 4), [history])
  const language = useTranslationLanguage()
  const elapsed = (timestamp: number) => {
    const age = timeAgo(timestamp, now.getTime())
    if (language !== 'it') return age
    return age === 'now' ? 'ora' : age.replace('d ago', 'g fa').replace(' ago', ' fa')
  }
  const flags = useSettingsStore((state) => state.settings.features)
  const signal = useSettingsStore((state) => state.settings.appearance.signalColor)
  const clock = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`
  const date = now.toLocaleDateString(language, { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' })
  const zone = zoneLabel(now, language)

  useEffect(() => {
    // La Hub non ha una barra di ricerca visibile: Ctrl/Cmd+F apre la command palette.
    const onKey = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && !event.shiftKey && !event.altKey && event.key.toLowerCase() === 'f') {
        event.preventDefault()
        document.dispatchEvent(new CustomEvent('adomnia:open-palette'))
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  return (
    <div data-hub-page style={{ '--hub-signal': validAccent(signal) ? signal : DEFAULT_SIGNAL_COLOR } as CSSProperties}>
      <main className="hub-main">
        <header className="hub-hero">
          <DotMatrixWave className="hub-dot-wave" />
          <div className="hub-copy">
            <h1 data-long={phrase.title.length > 23}>{phrase.title}</h1>
            <p>{phrase.subtitle}</p>
          </div>
          <div className="hub-clock">
            <time dateTime={now.toISOString()}>{clock}</time>
            <div className="hub-zone"><span><MapPin size={16} />{zone.join(', ')}</span><span>{date}</span></div>
          </div>
        </header>

        <section className="hub-start-actions" aria-label={t('Start here')}>
          {START_ACTIONS.filter(item => isFeatureVisible(item.id, flags)).map(({ id, label, mark, description }) => (
            <button type="button" key={id} {...panelIntent(id)} data-action={id} onClick={() => open(id)}>
              <i className="hub-module-mark" aria-hidden="true" style={{ '--mark': `url(${mark})` } as CSSProperties} />
              <div>{label}<small>{description[language === 'it' ? 1 : 0]}</small></div>
              <ArrowUpRight size={18} strokeWidth={1.5} />
            </button>
          ))}
        </section>

        <div className="hub-tools">
          <HubAgentSection italian={language === 'it'} />
          <HubTeamWorkspace italian={language === 'it'} />
        </div>

        <HubOverview now={now} italian={language === 'it'} project={recent[0] ? { name: recent[0].projectName, root: recent[0].projectRoot } : null} />

        <div className="hub-recents">
        <section className="hub-recent" aria-labelledby="hub-recent-title">
          <header>
            <p id="hub-recent-title" className="hub-eyebrow">{t('Recent files')}</p>
            {recent.length > 0 && <button type="button" {...panelIntent('codestudio')} onClick={() => open('codestudio')}>{t('View all')}<ArrowUpRight size={16} strokeWidth={1.5} /></button>}
          </header>
          {recent.length > 0
            ? <ul>{recent.slice(0, RECENT_ROWS).map((file) => (
                <li key={`${file.projectRoot}:${file.relativePath}`}>
                  <button type="button" {...panelIntent('codestudio')} onClick={() => void openRecentFile(file)} title={`${file.projectRoot}/${file.relativePath}`}>
                    <span className="hub-file-icon"><Suspense fallback={<FileText size={22} strokeWidth={1.4} />}><FileIcon name={file.name} relativePath={file.relativePath} size={26} /></Suspense></span>
                    <span className="hub-file-name">{file.name}</span>
                    <span className="hub-file-path">{file.projectName}/{file.relativePath}</span>
                    <time dateTime={new Date(file.openedAt).toISOString()}>{elapsed(file.openedAt)}</time>
                  </button>
                </li>
              ))}</ul>
            : <p className="hub-empty">{t('Files you open in Code Studio appear here.')}</p>}
        </section>

        <section className="hub-recent hub-requests" aria-labelledby="hub-requests-title">
          <header>
            <p id="hub-requests-title" className="hub-eyebrow">{t('Recent Requests')}</p>
            <button type="button" {...panelIntent('history')} onClick={() => open('history')}>{t('History')}<ArrowUpRight size={16} strokeWidth={1.5} /></button>
          </header>
          {requests.length === 0 ? (
            <p className="hub-empty">{language === 'it' ? 'Le richieste inviate da API Core appariranno qui.' : 'Requests sent from API Core will appear here.'}</p>
          ) : <ul>
            {requests.map((entry) => (
              <li key={entry.id}>
                <button type="button" {...panelIntent('collections')} onClick={() => openRecentRequest(entry)} title={`${entry.method} ${entry.url}`}>
                  <span className="hub-request-method" data-method={entry.method.toUpperCase()}>{entry.method}</span>
                  <span className="hub-file-name">{entry.name}</span>
                  <span className="hub-file-path">{entry.url}</span>
                  <span className="hub-request-meta">
                    <b className={entry.failed ? 'is-error' : 'is-ok'}>{entry.status || 'ERR'}</b>
                    <time dateTime={entry.recordedAt ? new Date(entry.recordedAt).toISOString() : undefined}>{entry.recordedAt ? elapsed(entry.recordedAt) : '—'}</time>
                  </span>
                </button>
              </li>
            ))}
          </ul>}
        </section>
        </div>
      </main>
    </div>
  )
}
