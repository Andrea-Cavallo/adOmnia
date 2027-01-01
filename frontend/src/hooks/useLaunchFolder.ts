import { useEffect } from 'react'
import { consumeLaunchFolder, listenForLaunchFolder } from '@/lib/launchFolder'

/**
 * Opens the folder the app was launched with (adomnia <folder>) and switches
 * the window to the folder of later launches (the app is single instance).
 */
export function useLaunchFolder(): void {
  useEffect(() => {
    void consumeLaunchFolder()
    return listenForLaunchFolder()
  }, [])
}
