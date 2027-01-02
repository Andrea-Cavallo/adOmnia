import { Events } from '@wailsio/runtime'
import { uid } from '@/lib/types'
import { useSettingsStore } from '@/stores/settings'

/**
 * Keeps the look the same in every window. Each window has its own copy of the settings, read when it
 * opens: without this, a theme chosen in one window reaches the others only after a restart, and their
 * next save would write the old one back.
 */
const APPEARANCE_EVENT = 'appearance:changed'
const LOOK_KEYS = ['themeId', 'theme', 'baseColor', 'modeBases', 'accentColor', 'signalColor', 'jsonColors'] as const

type Appearance = ReturnType<typeof useSettingsStore.getState>['settings']['appearance']
type Look = Pick<Appearance, (typeof LOOK_KEYS)[number]>
interface AppearanceMessage { source: string; look: Look }

/** Every key is present, so a color missing in the message is cleared instead of kept. */
const pickLook = (from: Look): Look => Object.fromEntries(LOOK_KEYS.map((key) => [key, from[key]])) as unknown as Look

export function startAppearanceSync(): () => void {
  const source = uid()
  let known = JSON.stringify(pickLook(useSettingsStore.getState().settings.appearance))
  let timer: ReturnType<typeof setTimeout> | undefined
  const send = () => {
    timer = undefined
    const look = pickLook(useSettingsStore.getState().settings.appearance)
    const message: AppearanceMessage = { source, look }
    void Promise.resolve(Events.Emit(APPEARANCE_EVENT, message)).catch((error) => console.error('[appearance-sync] the look could not be sent to the other windows', error))
  }
  const unsubscribe = useSettingsStore.subscribe((state, previous) => {
    if (state.settings?.appearance === previous.settings?.appearance) return
    const next = JSON.stringify(pickLook(state.settings.appearance))
    if (next === known) return
    known = next
    // The saved settings every window reads at start are not a change. One click updates the store
    // several times: a single message carries the result.
    if (previous.loaded) timer ??= setTimeout(send, 0)
  })
  const off = Events.On(APPEARANCE_EVENT, (event) => {
    const message = event.data as AppearanceMessage | null
    if (!message?.look || message.source === source) return
    const look = pickLook(message.look)
    known = JSON.stringify(look)
    // Not saved here: the window where it changed has already written the settings.
    useSettingsStore.setState((state) => ({ settings: { ...state.settings, appearance: { ...state.settings.appearance, ...look } } }))
  })
  return () => { clearTimeout(timer); unsubscribe(); off() }
}
