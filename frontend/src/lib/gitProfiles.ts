import { clearManagedSecret, hydrateManagedSecret, persistManagedSecret } from '@/lib/managedSecrets'

const KEY = 'adomnia.git.profiles'

function tokenScope(id: string): string {
  return `git-profile:${id}:token`
}

export interface GitProfile {
  id: string
  label: string
  name: string
  email: string
  hostPattern: string
  autoApply: boolean
  provider: 'github' | 'gitlab' | 'bitbucket' | 'azure'
  baseURL: string
  username: string
  tokenRef: string
}

export function loadGitProfiles(): GitProfile[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(KEY) || '[]') as unknown
    if (!Array.isArray(parsed)) return []
    const loaded = parsed.filter((item): item is GitProfile => Boolean(item && typeof item === 'object' && typeof (item as GitProfile).id === 'string')).map((item) => {
      const storedToken = typeof item.tokenRef === 'string' ? item.tokenRef : ''
      if (storedToken && !storedToken.trim().startsWith('vault:')) {
        persistManagedSecret(tokenScope(item.id), storedToken)
      }
      return {
        ...item,
        provider: item.provider || 'github',
        baseURL: item.baseURL || '',
        username: item.username || '',
        tokenRef: storedToken && !storedToken.trim().startsWith('vault:')
          ? storedToken
          : hydrateManagedSecret(tokenScope(item.id), storedToken),
      }
    })
    persist(loaded)
    return loaded
  } catch { return [] }
}

function persist(profiles: GitProfile[]) {
  const safeProfiles = profiles.map((profile) => ({
    ...profile,
    tokenRef: persistManagedSecret(tokenScope(profile.id), profile.tokenRef),
  }))
  try { localStorage.setItem(KEY, JSON.stringify(safeProfiles)) } catch { /* best effort */ }
}

export function saveGitProfile(profiles: GitProfile[], profile: Omit<GitProfile, 'id'> & { id?: string }): GitProfile[] {
  const id = profile.id || `git-profile-${Array.from(crypto.getRandomValues(new Uint8Array(6)), (byte) => byte.toString(16).padStart(2, '0')).join('')}`
  const next = [{ ...profile, id }, ...profiles.filter((item) => item.id !== id)]
  persist(next)
  return next
}

export function removeGitProfile(profiles: GitProfile[], id: string): GitProfile[] {
  const next = profiles.filter((profile) => profile.id !== id)
  persist(next)
  clearManagedSecret(tokenScope(id))
  return next
}

export function matchingGitProfile(profiles: GitProfile[], remoteURLs: string[]): GitProfile | undefined {
  // SECURITY(F-b5d6805f89): prima hostPattern veniva cercato come substring
  // nell'intera URL ("github.com" matchava "https://github.com.evil.io/x.git"),
  // selezionando il profilo con il token dell'utente per un host attaccante.
  // Ora parsifichiamo ogni remote URL e confrontiamo l'hostname esatto o su
  // boundary di punto.
  const hosts = remoteURLs
    .map((u) => {
      try {
        // Gestisce sia URL complete (https://...) sia forme SCP-like (git@host:path).
        const normalized = u.includes('://') ? u : `https://${u.replace(/^[^@]+@/, '')}`
        return new URL(normalized).hostname.toLowerCase()
      } catch {
        return ''
      }
    })
    .filter(Boolean)

  return profiles.find((profile) => {
    if (!profile.autoApply || !profile.hostPattern.trim()) return false
    const pattern = profile.hostPattern.trim().toLowerCase()
    return hosts.some((host) => host === pattern || host.endsWith(`.${pattern}`))
  })
}
