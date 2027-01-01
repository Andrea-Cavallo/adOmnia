import { describe, expect, it } from 'vitest'
import { bloodRunRequest, findBloodTargets, isBloodRun } from './codeStudioBloodTargets'
import { findRunTargets } from './codeStudioRunTargets'

const source = '/// Preview app\nnamespace shop.main\n\n/// Entry\npub fn main() -> u8 {\n    0\n}\n'
const project = {
  rootPath: 'C:\\work\\shop',
  units: [
    { language: 'typescript', root: 'C:\\work\\shop\\src' },
    { language: 'blood', root: 'C:\\work\\shop' },
    { language: 'blood', root: 'C:\\work\\shop\\libs\\pay' },
  ],
}

describe('Blood run targets', () => {
  it('puts the gutter play on fn main', () => {
    expect(findRunTargets('src/main.blood', source)).toEqual([
      { line: 5, kind: 'blood-main', name: 'main', relativePath: 'src/main.blood', entry: 'shop.main.main' },
    ])
    expect(findRunTargets('src/main.blood', 'namespace a\n// fn main()\nfn main_menu() {}\nfn App.main() {}\n')).toEqual([])
  })

  it('runs the entry from the folder of its package.blood', () => {
    const [target] = findBloodTargets('src/main.blood', source)
    expect(bloodRunRequest(project, target)).toEqual({ language: 'blood', target: 'blood', workingDirectory: '', programArguments: ['run', 'shop.main.main'] })
    expect(bloodRunRequest(project, { ...target, relativePath: 'libs/pay/src/main.blood' }).workingDirectory).toBe('libs/pay')
  })

  it('runs a loose file by name', () => {
    const [target] = findBloodTargets('try/x.blood', source)
    expect(bloodRunRequest({ rootPath: 'C:\\work\\shop', units: [] }, target)).toEqual({ language: 'blood', target: 'blood', workingDirectory: 'try', programArguments: ['run', 'x.blood'] })
  })
})

describe('isBloodRun', () => {
  const run = (command: string, kind = 'command', workingDirectory = 'C:\\work\\shop') => isBloodRun({ kind, command, workingDirectory }, project)

  it('accepts a running program, not tests, builds or other tools', () => {
    for (const command of ['blood run', 'blood run shop.main.main', 'blood --quiet run x.blood', 'C:\\Blood\\bin\\blood.exe run', '"C:\\My Tools\\blood.exe" run']) expect(run(command), command).toBe(true)
    for (const command of ['blood --json test', 'blood build --dev', 'blood runner', 'go run .', 'npm run blood run']) expect(run(command), command).toBe(false)
  })

  it('accepts the built program of a Blood unit only', () => {
    expect(run('build/shop.exe', 'binary')).toBe(true)
    expect(run('build/shop.exe', 'binary', 'C:\\work\\shop\\src')).toBe(false)
    expect(run('blood-helper.exe', 'command')).toBe(false)
  })
})
