import { confirm } from '@/lib/confirmDialog'
import { subscribeGoIDEEvents } from '@/lib/code-studio-api'
import { beginToolInstall, endToolInstall } from '@/stores/codeStudioToolInstall'
import { studioToast } from '@/stores/codeStudioToast'

interface InstallPlanPreview { title: string; command: string; note: string; task: string; label: string }

export interface VisibleInstall {
  preview: () => Promise<InstallPlanPreview>
  install: () => Promise<{ id: string }>
  confirmLabel: string
  done: string
  /** Called after a successful install, e.g. to reload what the tool unlocks. */
  onDone?: () => void
  /** Shows why the command did not start; without it a toast does. */
  onRefused?: (message: string) => void
  /** Called when the command ran and failed, with the id of its run. */
  onFailed?: (runId: string) => void
}

/**
 * Installs a tool the visible way: the exact command in the confirmation, the output in the Run console, a
 * task in the status bar until the process ends (codeStudioToolInstall). Never silent.
 */
export async function runVisibleInstall(sessionId: string, target: VisibleInstall): Promise<void> {
  try {
    const plan = await target.preview()
    const approved = await confirm({ title: plan.title, message: `Command: ${plan.command}\n\n${plan.note}`, confirmLabel: target.confirmLabel })
    if (!approved) return
    const ends = watchRunEnds()
    try {
      const execution = await target.install()
      beginToolInstall(sessionId, plan.task, plan.label)
      ends.when(execution.id, (succeeded) => {
        endToolInstall(sessionId, plan.task, succeeded)
        if (!succeeded) return target.onFailed?.(execution.id)
        studioToast(target.done, 'success')
        target.onDone?.()
      })
    } catch (reason) {
      ends.stop()
      throw reason
    }
  } catch (reason) {
    const message = reason instanceof Error ? reason.message : String(reason)
    if (target.onRefused) target.onRefused(message)
    else studioToast(message, 'info')
  }
}

/** Listens before the command starts: a quick one can end before its run id is known here. */
function watchRunEnds() {
  const ended = new Map<string, boolean>()
  let wanted: { id: string; done: (succeeded: boolean) => void } | null = null
  const settle = () => {
    const succeeded = wanted ? ended.get(wanted.id) : undefined
    if (!wanted || succeeded === undefined) return
    stop()
    wanted.done(succeeded)
  }
  const stop = subscribeGoIDEEvents((event) => {
    if (event.type !== 'run.finished') return
    const finished = event.payload as { id?: string; exitCode?: number | null; status?: string }
    if (!finished.id) return
    ended.set(finished.id, finished.exitCode === 0 || finished.status === 'exited')
    settle()
  })
  return {
    stop,
    when: (id: string, done: (succeeded: boolean) => void) => {
      wanted = { id, done }
      settle()
    },
  }
}
