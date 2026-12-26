import { create } from 'zustand'
import * as RemoteSSH from '../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import type { ServerTool } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/models'
import { installGoIDEToolchain, listGoIDEToolchainReleases, subscribeGoIDEEvents, type GoIDEToolchainInstallation } from '@/lib/code-studio-api'
import { confirm } from '@/lib/confirmDialog'
import { useCodeStudioLspStore } from './codeStudioLsp'
import { beginToolInstall, endToolInstall } from './codeStudioToolInstall'
import { studioToast } from './codeStudioToast'

const GO_TASK = 'remote-go-install'

interface RemoteToolsState {
  /** Tools found on the server, by remote session. */
  tools: Record<string, ServerTool[]>
  errors: Record<string, string | null>
  busy: Record<string, boolean>
  detect: (sessionId: string) => Promise<void>
  /** Chooses the binary on the server for this host; '' goes back to the automatic search. */
  choose: (sessionId: string, tool: string, path: string) => Promise<boolean>
  installGo: (sessionId: string, host: string) => Promise<void>
}

const message = (error: unknown) => (error instanceof Error ? error.message : String(error))
const finished = (status?: string) => status === 'installed' || status === 'failed' || status === 'cancelled'

export const useRemoteToolsStore = create<RemoteToolsState>((set, get) => {
  const load = async (sessionId: string, request: () => Promise<{ tools: ServerTool[] }>): Promise<boolean> => {
    set((state) => ({ busy: { ...state.busy, [sessionId]: true }, errors: { ...state.errors, [sessionId]: null } }))
    try {
      const { tools } = await request()
      set((state) => ({ tools: { ...state.tools, [sessionId]: tools } }))
      return true
    } catch (error) {
      set((state) => ({ errors: { ...state.errors, [sessionId]: message(error) } }))
      return false
    } finally {
      set((state) => ({ busy: { ...state.busy, [sessionId]: false } }))
    }
  }

  return {
    tools: {}, errors: {}, busy: {},
    detect: async (sessionId) => { await load(sessionId, () => RemoteSSH.ServerTools(sessionId)) },
    choose: async (sessionId, tool, path) => {
      const chosen = await load(sessionId, () => RemoteSSH.SetServerTool(sessionId, tool, path))
      if (chosen && (tool === 'go' || tool === 'gopls')) void useCodeStudioLspStore.getState().refreshAfterToolchainChange(sessionId)
      return chosen
    },

    installGo: async (sessionId, host) => {
      let stop = () => {}
      try {
        const release = (await listGoIDEToolchainReleases(sessionId)).find((item) => item.stable)
        if (!release) throw new Error('No stable Go release is available for this server.')
        const approved = await confirm({
          title: `Install ${release.version} on ${host}?`,
          message: `The server downloads https://go.dev/dl/${release.filename} into ~/.adomnia-server/toolchains and checks its SHA-256. No sudo, nothing outside your home, and this computer is not changed.`,
          confirmLabel: 'Install on Server',
        })
        if (!approved) return
        // Before the request: a download that fails at once would end before its answer arrives.
        stop = subscribeGoIDEEvents((event) => {
          const state = event.type === 'toolchain.install.progress' && event.sessionId === sessionId ? event.payload as GoIDEToolchainInstallation : null
          if (!state || state.version !== release.version || !finished(state.status)) return
          stop()
          const succeeded = state.status === 'installed' && !!state.goBinary
          endToolInstall(sessionId, GO_TASK, succeeded)
          if (!succeeded) return studioToast(`${release.version} was not installed on the server: ${state.message ?? state.status}`, 'info')
          // Saved as this host's choice, so it is still there after a reconnect.
          void get().choose(sessionId, 'go', state.goBinary!).then((ok) => { if (ok) studioToast(`${release.version} is installed on ${host}`, 'success') })
        })
        beginToolInstall(sessionId, GO_TASK, `Installing ${release.version}…`)
        await installGoIDEToolchain(sessionId, release.version, false)
      } catch (error) {
        stop()
        endToolInstall(sessionId, GO_TASK, false)
        studioToast(message(error), 'info')
      }
    },
  }
})
