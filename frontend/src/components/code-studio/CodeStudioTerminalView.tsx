import { terminalFlow } from './terminalResize'
import { terminalAppearance, terminalPlatform } from '@/lib/code-studio/terminalAppearance'
import { useEffect, useRef } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { SearchAddon } from '@xterm/addon-search'
import '@xterm/xterm/css/xterm.css'
import { codeStudioTerminalTheme, terminalLinkColor } from './codeStudioTerminalTheme'
import { closeGoIDETerminal, resizeGoIDETerminal, writeGoIDETerminal } from '@/lib/code-studio-api'
import { attachTerminal, forgetTerminal } from './codeStudioTerminalBus'
import { TerminalLineTracker, cleanBufferText, findTerminalLinks, type CodeStudioTerminalLink } from './codeStudioTerminalLinks'
import { useSettingsStore } from '@/stores/settings'

interface CodeStudioTerminalViewProps {
  terminalId: string
  active: boolean
  onExit: (terminalId: string) => void
  /** Click su "file.go:12" o su un frame di stack trace. */
  onOpenLink: (terminalId: string, link: CodeStudioTerminalLink) => void
  /** Riga digitata e confermata con Invio (cronologia e rilevamento dei comandi go). */
  onCommand: (terminalId: string, command: string) => void
  /** Ctrl+F dentro il terminale. */
  onFind: () => void
  onFocus: (terminalId: string) => void
}

/** Istanze montate, per le azioni del toolbar (ricerca, copia, cronologia) sul terminale a fuoco. */
export interface CodeStudioTerminalHandle {
  search: SearchAddon
  cleanText: () => string
  paste: (text: string) => void
  clear: () => void
  focus: () => void
}

type Look = Pick<ReturnType<typeof useSettingsStore.getState>['settings']['appearance'], 'theme' | 'accentColor' | 'terminal'>

const terminalThemeOf = ({ theme, accentColor, terminal }: Look) => codeStudioTerminalTheme(theme, accentColor, terminalAppearance(terminal).preset)

const handles = new Map<string, CodeStudioTerminalHandle>()

export function terminalHandle(terminalId: string | null): CodeStudioTerminalHandle | undefined {
  return terminalId ? handles.get(terminalId) : undefined
}

/**
 * Una istanza xterm collegata a un PTY reale. L'output arriva dagli eventi
 * backend e viene scritto direttamente nel terminale: non passa mai dallo stato
 * React, altrimenti un comando prolisso provocherebbe un re-render per blocco.
 */
export function CodeStudioTerminalView({ terminalId, active, onExit, onOpenLink, onCommand, onFind, onFocus }: CodeStudioTerminalViewProps) {
  const host = useRef<HTMLDivElement | null>(null)
  const terminal = useRef<Terminal | null>(null)
  /** Fits the view and the shell to the panel; false while it cannot be measured. */
  const refitView = useRef<(() => boolean) | null>(null)
  const appearance = useSettingsStore(state => state.settings.appearance.terminal)
  const options = terminalAppearance(appearance)
  const accentColor = useSettingsStore(state => state.settings.appearance.accentColor)
  const theme = useSettingsStore((state) => (state.settings.appearance.theme === 'light' ? 'light' : 'dark'))
  // I callback cambiano a ogni render del pannello: il terminale legge sempre l'ultima versione.
  const callbacks = useRef({ onExit, onOpenLink, onCommand, onFind, onFocus })
  callbacks.current = { onExit, onOpenLink, onCommand, onFind, onFocus }

  useEffect(() => {
    if (!host.current) return
    const instance = new Terminal({
      convertEol: false,
      cursorBlink: options.cursorBlink,
      cursorStyle: options.cursorStyle,
      letterSpacing: options.letterSpacing,
      fontFamily: options.fontFamily || terminalFontFamily(),
      fontSize: options.fontSize,
      lineHeight: options.lineHeight,
      scrollback: options.scrollback,
      theme: terminalThemeOf({ theme, accentColor, terminal: appearance }),
      allowProposedApi: true,
      ...terminalPlatform(),
    })
    const fitAddon = new FitAddon()
    const searchAddon = new SearchAddon()
    instance.loadAddon(fitAddon)
    instance.loadAddon(searchAddon)
    instance.open(host.current)
    terminal.current = instance

    let linkHighlight: { dispose: () => void } | undefined
    const clearLinkHighlight = () => { linkHighlight?.dispose(); linkHighlight = undefined }
    // ponytail: i link si cercano riga per riga; un percorso spezzato dal wrap non è cliccabile.
    const links = instance.registerLinkProvider({
      provideLinks(row, callback) {
        const text = instance.buffer.active.getLine(row - 1)?.translateToString(true) ?? ''
        callback(findTerminalLinks(text).map((link) => ({
          range: { start: { x: link.start + 1, y: row }, end: { x: link.end, y: row } },
          text: text.slice(link.start, link.end),
          decorations: { pointerCursor: true, underline: true },
          hover: () => {
            clearLinkHighlight()
            const marker = instance.registerMarker(row - 1 - instance.buffer.active.baseY - instance.buffer.active.cursorY)
            if (!marker) return
            const look = useSettingsStore.getState().settings.appearance
            const color = terminalLinkColor(look.theme, terminalAppearance(look.terminal).preset)
            const decoration = instance.registerDecoration({ marker, x: link.start, width: link.end - link.start, foregroundColor: color, layer: 'top' })
            linkHighlight = { dispose: () => { decoration?.dispose(); marker.dispose() } }
          },
          leave: clearLinkHighlight,
          activate: (event) => {
            // Come negli IDE: il click semplice resta selezione, Ctrl/Cmd+click apre il file.
            if (event.ctrlKey || event.metaKey) callbacks.current.onOpenLink(terminalId, link)
          },
        })))
      },
    })

    instance.attachCustomKeyEventHandler((event) => {
      if (event.type === 'keydown' && (event.ctrlKey || event.metaKey) && !event.shiftKey && !event.altKey && event.key.toLowerCase() === 'f') {
        callbacks.current.onFind()
        return false
      }
      return true
    })

    const lines = new TerminalLineTracker()
    const handle: CodeStudioTerminalHandle = {
      search: searchAddon,
      cleanText: () => {
        const buffer = instance.buffer.active
        const rows = []
        for (let index = 0; index < buffer.length; index++) {
          const line = buffer.getLine(index)
          if (line) rows.push({ text: line.translateToString(true), wrapped: line.isWrapped })
        }
        return cleanBufferText(rows)
      },
      // Il testo si inserisce senza Invio: l'utente rilegge il comando prima di eseguirlo.
      paste: (text) => { instance.paste(text); instance.focus() },
      clear: () => instance.clear(),
      focus: () => instance.focus(),
    }
    handles.set(terminalId, handle)

    // Un pannello nascosto misura 0×0: adattarsi a quella misura restringerebbe la shell a poche colonne.
    const measurable = () => !!host.current && host.current.clientWidth > 0 && host.current.clientHeight > 0
    const flow = terminalFlow(instance, (cols, rows) => { void resizeGoIDETerminal(terminalId, cols, rows).catch(() => undefined) }, 'windowsPty' in terminalPlatform())
    let unsubscribe: (() => void) | null = null
    let followed = false // hidden while showing the latest output: a hidden view loses its scroll position
    const sendResize = () => {
      if (!measurable()) return false
      const size = fitAddon.proposeDimensions()
      if (!size || Number.isNaN(size.cols) || Number.isNaN(size.rows)) return false
      // Before the first output there is nothing to keep, and the history must be laid out at the real size.
      if (!unsubscribe) instance.resize(size.cols, size.rows)
      flow.resize(size.cols, size.rows)
      // Tornando visibile con le stesse dimensioni xterm non ridisegna da solo.
      instance.refresh(0, instance.rows - 1)
      return true
    }

    const inputHandler = instance.onData((data) => {
      for (const command of lines.push(data)) callbacks.current.onCommand(terminalId, command)
      void writeGoIDETerminal(terminalId, data).catch((reason) => {
        instance.writeln(`\r\n\x1b[31m${String(reason)}\x1b[0m`)
      })
    })
    const focusHandler = instance.textarea
    const onTextareaFocus = () => callbacks.current.onFocus(terminalId)
    focusHandler?.addEventListener('focus', onTextareaFocus)

    // La cronologia arriva dal bus e si riproduce solo quando la vista ha una misura reale,
    // così il testo non viene impaginato a due colonne mentre il pannello è nascosto.
    const attachWhenMeasurable = () => {
      if (!sendResize()) {
        followed ||= instance.buffer.active.viewportY === instance.buffer.active.baseY
        return
      }
      if (followed) instance.write('', () => instance.scrollToBottom())
      followed = false
      if (unsubscribe) return
      let history = true // old redraws in it must not be taken for the one of the resize just sent
      unsubscribe = attachTerminal(terminalId, (data) => { if (history) instance.write(data); else flow.write(data) }, () => {
        instance.writeln('\r\n\x1b[90m[process exited]\x1b[0m')
        callbacks.current.onExit(terminalId)
      })
      history = false
    }
    attachWhenMeasurable()
    refitView.current = sendResize

    const observer = new ResizeObserver(attachWhenMeasurable)
    observer.observe(host.current)

    // xterm misura le celle sul canvas all'avvio: se il font mono arriva dopo, si rimisura con il glifo giusto.
    let disposed = false
    void document.fonts.load(`${options.fontSize}px ${options.fontFamily || terminalFontFamily()}`).then(() => {
      if (disposed) return
      const latest = terminalAppearance(useSettingsStore.getState().settings.appearance.terminal)
      instance.options.fontFamily = latest.fontFamily || terminalFontFamily()
      sendResize()
    }).catch(() => undefined)

    return () => {
      disposed = true
      flow.dispose()
      observer.disconnect()
      unsubscribe?.()
      inputHandler.dispose()
      clearLinkHighlight()
      links.dispose()
      focusHandler?.removeEventListener('focus', onTextareaFocus)
      if (handles.get(terminalId) === handle) handles.delete(terminalId)
      // xterm accoda in open() un timer sul viewport: smontare nello stesso tick lo farebbe girare su un'istanza già distrutta.
      setTimeout(() => instance.dispose(), 0)
      terminal.current = null
      refitView.current = null
    }
    // terminalId identifica univocamente il PTY: cambiarlo significa un altro terminale.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [terminalId])

  useEffect(() => {
    const instance = terminal.current
    if (!instance) return
    const next = terminalAppearance(appearance)
    instance.options.theme = terminalThemeOf({ theme, accentColor, terminal: appearance })
    instance.options.fontSize = next.fontSize
    instance.options.fontFamily = next.fontFamily || terminalFontFamily()
    instance.options.lineHeight = next.lineHeight
    instance.options.letterSpacing = next.letterSpacing
    instance.options.cursorStyle = next.cursorStyle
    instance.options.cursorBlink = next.cursorBlink
    instance.options.scrollback = next.scrollback
    let disposed = false
    const refit = () => {
      if (!disposed) refitView.current?.()
    }
    refit()
    void document.fonts.load(`${next.fontSize}px ${next.fontFamily || terminalFontFamily()}`).then(refit).catch(() => undefined)
    return () => { disposed = true }
  }, [theme, accentColor, appearance, terminalId])

  // xterm paints on a canvas: another look of the same mode, or one from another window, changes only the tokens.
  useEffect(() => {
    const repaint = () => {
      if (terminal.current) terminal.current.options.theme = terminalThemeOf(useSettingsStore.getState().settings.appearance)
    }
    window.addEventListener('adomnia:theme-tokens', repaint)
    return () => window.removeEventListener('adomnia:theme-tokens', repaint)
  }, [])

  useEffect(() => {
    if (!active || !terminal.current) return
    // Il pannello nascosto ha dimensioni nulle: si rimisura solo quando è visibile (poi ci pensa il ResizeObserver).
    if (!host.current || host.current.clientWidth === 0) return
    refitView.current?.()
    terminal.current.focus()
  }, [active, terminalId])

  return <div ref={host} className="h-full w-full" data-terminal-id={terminalId} />
}

/** closeTerminal è esposto per la chiusura esplicita dalla barra dei tab. */
export async function closeTerminal(terminalId: string): Promise<void> {
  await closeGoIDETerminal(terminalId)
  forgetTerminal(terminalId)
}

const FALLBACK_MONO = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'

/** xterm misura i glifi su canvas, che non risolve le variabili CSS: serve il valore reale del token. */
function terminalFontFamily(): string {
  const root = getComputedStyle(document.body)
  const token = root.getPropertyValue('--skin-font-mono').trim() || root.getPropertyValue('--font-mono').trim()
  return token ? `${token}, ${FALLBACK_MONO}` : FALLBACK_MONO
}
