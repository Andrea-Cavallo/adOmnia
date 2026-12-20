/** Process roles the monitor reports: adOmnia itself is its Go backend plus the WebView2 processes. */
export interface RoleUsage { role?: string; ram: number; name?: string }

export interface ResourceSplit {
  /** adOmnia: the backend and its WebView. */
  app: number
  /** What the user's work started: services, language servers, debuggers, consoles. */
  stack: number
  /** Stack RAM by process name, largest first, for the tooltip. */
  stackBreakdown: Array<{ name: string; ram: number }>
}

const isApp = (role: string | undefined) => role === 'backend' || !!role?.startsWith('WebView2')

export function splitResources(processes: readonly RoleUsage[]): ResourceSplit {
  let app = 0
  const stack = new Map<string, number>()
  for (const process of processes) {
    if (isApp(process.role)) { app += process.ram; continue }
    const name = process.name || process.role || 'process'
    stack.set(name, (stack.get(name) ?? 0) + process.ram)
  }
  const stackBreakdown = [...stack].map(([name, ram]) => ({ name, ram })).sort((a, b) => b.ram - a.ram)
  return { app, stack: stackBreakdown.reduce((sum, item) => sum + item.ram, 0), stackBreakdown }
}
