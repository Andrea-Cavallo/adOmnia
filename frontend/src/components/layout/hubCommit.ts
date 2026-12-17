export interface HubCommit { hash: string; subject: string; age: string }

/** Parses one `git log --pretty="%h %s (%ar)"` line, as GitSync.Log returns it. */
export function parseLogLine(line: string | undefined): HubCommit | null {
  const match = /^(\S+) (.*) \(([^()]+)\)$/.exec(line?.trim() ?? '')
  return match ? { hash: match[1], subject: match[2], age: match[3] } : null
}

/** "github.com/owner/repo" from a remote web URL, for a compact Hub label. */
export function remoteLabel(url: string): string {
  return url.replace(/^https?:\/\//, '').replace(/\.git$/, '').replace(/\/$/, '')
}
