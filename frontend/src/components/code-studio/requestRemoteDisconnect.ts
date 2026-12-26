import { confirm } from '@/lib/confirmDialog'
import { useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'

export async function requestRemoteDisconnect(id?: string | null) {
  if (!id) return
  const store = useRemoteSSHStore.getState()
  const status = store.statuses[id]
  if (!status) return
  const approved = await confirm({
    title: 'Disconnect from the server?', message: 'The remote folders close, and running programs and installs stop with the helper. You are asked first about unsaved files.',
    details: [{ label: 'Host', value: status.label, mono: true }, { label: 'Remote folders', value: status.roots?.join(', ') || 'none', mono: true }],
    confirmLabel: 'Disconnect', variant: 'danger',
  })
  if (approved) await store.disconnect(id)
}
