import * as AppBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/app'

/** Whether the experimental native (FluidUI) windows can open on this build (#421). */
export interface NativeUIStatus {
  enabled: boolean
  supported: boolean
  reason: string
}

const UNAVAILABLE: NativeUIStatus = { enabled: false, supported: false, reason: 'Desktop runtime unavailable' }

let cached: Promise<NativeUIStatus> | null = null

/** Asked once per session: the flag and the build do not change while running. */
export function nativeUIStatus(): Promise<NativeUIStatus> {
  cached ??= AppBindings.NativeUIStatus().then(
    (status) => ({ enabled: status.enabled, supported: status.supported, reason: status.reason }),
    () => UNAVAILABLE,
  )
  return cached
}

export function isNativeUIReady(status: NativeUIStatus | null): boolean {
  return Boolean(status?.enabled && status.supported)
}

/** Opens the GPU-drawn Log Viewer window on a log file. */
export async function openNativeLogViewer(path: string): Promise<void> {
  const target = path.trim()
  if (!target) throw new Error('Enter the full path of the log file.')
  await AppBindings.OpenNativeLogViewer(target)
}
