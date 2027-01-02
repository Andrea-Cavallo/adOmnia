import { confirm } from '@/lib/confirmDialog'
import { watchRunEnds } from '@/lib/code-studio/runEnds'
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
        if (!succeeded) return
        studioToast(target.done, 'success')
        target.onDone?.()
      })
    } catch (reason) {
      ends.stop()
      throw reason
    }
  } catch (reason) {
    studioToast(reason instanceof Error ? reason.message : String(reason), 'info')
  }
}
