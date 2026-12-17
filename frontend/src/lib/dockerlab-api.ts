import * as DockerLabBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/dockerlab'
export interface PresetDef {
  id: string
  name: string
  description: string
  tag: string
  services: Record<string, DockerService>
  volumes?: string[]
  networks?: string[]
  envVars: Record<string, string>
  readmeIntro: string
  readmeSteps: string[]
}

export interface DockerService {
  image: string
  ports: string[]
  environment?: Record<string, string>
  volumes?: string[]
  command?: string
  dependsOn?: string[]
  restart?: string
  healthCheck?: {
    test: string[]
    interval: string
    timeout: string
    retries: number
  }
  networks?: string[]
}

export interface LabOutput {
  composeContent: string
  envContent: string
  readmeContent: string
}

export interface ContainerStatus {
  id: string
  name: string
  image: string
  state: string
  status: string
  ports: string
  running: boolean
  /** healthy, unhealthy, starting; absent when the image has no healthcheck. */
  health?: string
}

export interface LabRunResult {
  projectName: string
  dir: string
  ids: string[]
  output: string
}

export interface LabInfo {
  projectName: string
  status: string
  configFiles: string
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
// Wails 3 has no `window.go` global; services come from generated bindings.
interface LabBindings {
  GenerateLab(ids: string[]): Promise<LabOutput>
  LabUp(ids: string[]): Promise<LabRunResult>
  LabDown(projectName: string): Promise<string>
  LabStatus(projectName: string): Promise<ContainerStatus[]>
  LabLogs(projectName: string, lines: number): Promise<string>
  LabList(): Promise<LabInfo[]>
}

function getBinding(): LabBindings {
  return DockerLabBindings as LabBindings
}

export async function generateLab(ids: string[]): Promise<LabOutput> {
  const b = getBinding()
  if (!b) return { composeContent: '', envContent: '', readmeContent: '' }
  return await b.GenerateLab(ids)
}

export async function labUp(ids: string[]): Promise<LabRunResult> {
  const b = getBinding()
  if (!b) throw new Error('Docker Lab backend not available')
  return await b.LabUp(ids)
}

export async function labDown(projectName: string): Promise<string> {
  const b = getBinding()
  if (!b) throw new Error('Docker Lab backend not available')
  return await b.LabDown(projectName)
}

export async function labStatus(projectName: string): Promise<ContainerStatus[]> {
  const b = getBinding()
  if (!b) return []
  try {
    return await b.LabStatus(projectName)
  } catch {
    return []
  }
}

export async function labLogs(projectName: string, lines = 150): Promise<string> {
  const b = getBinding()
  if (!b) return ''
  try {
    return await b.LabLogs(projectName, lines)
  } catch {
    return ''
  }
}

export async function labList(): Promise<LabInfo[]> {
  const b = getBinding()
  if (!b) return []
  try {
    return await b.LabList()
  } catch {
    return []
  }
}

/** Restarts one container of the lab, or every service when containerId is empty. */
export async function labRestart(projectName: string, containerId = ''): Promise<string> {
  return await DockerLabBindings.LabRestart(projectName, containerId)
}

/** Runs a command in the embedded Docker Lab console without opening an OS terminal. */
export async function labExec(projectName: string, containerId: string, command: string): Promise<string> {
  return await DockerLabBindings.LabExec(projectName, containerId, command)
}

export async function quarkusDevServices(): Promise<ContainerStatus[]> {
  return (await DockerLabBindings.QuarkusDevServices()) ?? []
}
