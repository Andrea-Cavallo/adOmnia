import { describe, expect, it } from 'vitest'
import type { GoIDERunConfiguration } from '@/lib/code-studio-api'
import type { Suggestion } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/ide/run/models'
import { isComposeFile, runningComposeUps, runningUnitExecutions, savedStartConfiguration, startSuggestion } from './codeStudioUnitRun'
import { buildTreeMenu } from './codeStudioTreeMenu'

// Le proposte che GetRunSuggestions restituisce davvero per adomnia-logistics (Go + Maven + FastAPI + compose).
const suggestion = (action: string, workingDirectory: string, kind: string, title: string, programArguments: string[] = []) =>
  ({ id: title, language: '', title, action, unitRoot: '', saved: false, configuration: { workingDirectory, kind, programArguments } }) as unknown as Suggestion
const LOGISTICS = [
  suggestion('test', 'shipment-legacy', 'test', 'Go · Test shipment-legacy'),
  suggestion('run', 'shipment-legacy', 'package', 'Go · Run shipment-legacy'),
  suggestion('run', 'tracking-service', 'command', 'Maven · mvn spring-boot:run', ['spring-boot:run']),
  suggestion('build', 'tracking-service', 'command', 'Maven · mvn package', ['package']),
  suggestion('run', 'ops-analytics', 'module', 'FastAPI · uvicorn main:app'),
  suggestion('run', 'ops-analytics', 'script', 'Python · main.py'),
  suggestion('run', '.', 'docker-compose', 'Compose · kafka', ['up', 'kafka']),
]

const config = (workingDirectory: string, kind: string, programArguments: string[] = []) => ({ id: `${workingDirectory}-${kind}`, workingDirectory, kind, programArguments }) as unknown as GoIDERunConfiguration

describe('unit run from the project tree', () => {
  it('picks the start command of each service', () => {
    expect(startSuggestion(LOGISTICS, 'shipment-legacy')?.title).toBe('Go · Run shipment-legacy')
    expect(startSuggestion(LOGISTICS, 'tracking-service')?.title).toBe('Maven · mvn spring-boot:run')
    expect(startSuggestion(LOGISTICS, 'ops-analytics')?.title).toBe('FastAPI · uvicorn main:app')
    expect(startSuggestion(LOGISTICS, 'docs')).toBeNull()
  })

  it("reuses the user's saved configuration, never a test or build one", () => {
    const configs = [config('tracking-service', 'command', ['clean', 'install']), config('tracking-service', 'test'), config('tracking-service/', 'main')]
    expect(savedStartConfiguration(configs, 'tracking-service')?.id).toBe('tracking-service/-main')
    expect(savedStartConfiguration([config('tracking-service', 'command', ['package'])], 'tracking-service')).toBeNull()
  })

  it('offers Run and Debug only on unit folders', () => {
    const base = { canPaste: false, vcsAvailable: false, hasGoModule: false, changedPaths: [] }
    const folder = { name: 'ops-analytics', relativePath: 'ops-analytics', directory: true } as never
    const ids = (unitLanguage?: string) => buildTreeMenu(folder, { ...base, unitLanguage }).map((item) => item.id)
    expect(ids('Python')).toEqual(expect.arrayContaining(['runUnit', 'debugUnit']))
    expect(ids()).not.toContain('runUnit')
    // The project root (null entry) can be a unit too.
    expect(buildTreeMenu(null, { ...base, unitLanguage: 'Blood' }).map((item) => item.id)).toContain('runUnit')
  })
})

describe('tree stop buttons', () => {
  const run = (id: string, workingDirectory: string, status = 'running', kind = 'command', command = '') => ({ id, sessionId: 's', kind, status, command, workingDirectory })
  it('finds the live runs of a unit by its absolute folder, ignoring case and separators', () => {
    const executions = [run('a', 'C:\\Logistics\\ops-analytics'), run('b', 'C:/logistics/ops-analytics', 'exited'), run('c', 'C:/logistics/x/ops-analytics')]
    expect(runningUnitExecutions(executions, 's', ['C:/Logistics', ''], 'ops-analytics')).toEqual(['a'])
  })
  it('recognises Compose files and their running up', () => {
    expect(isComposeFile('docker-compose.yml')).toBe(true)
    expect(isComposeFile('compose.dev.yaml')).toBe(true)
    expect(isComposeFile('config.yml')).toBe(false)
    const executions = [run('up', '/p', 'running', 'docker-compose', 'docker compose -f docker-compose.yml up'), run('down', '/p', 'running', 'docker-compose', 'docker compose -f docker-compose.yml down')]
    expect(runningComposeUps(executions, 's', 'docker-compose.yml')).toEqual(['up'])
  })
})
