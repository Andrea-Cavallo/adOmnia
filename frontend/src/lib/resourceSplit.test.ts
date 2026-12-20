import { describe, expect, it } from 'vitest'
import { splitResources } from './resourceSplit'

describe('splitResources', () => {
  it('separates adOmnia (backend + WebView2) from the stack it launched', () => {
    const split = splitResources([
      { role: 'backend', ram: 200, name: 'adomnia.exe' },
      { role: 'WebView2 / renderer', ram: 300, name: 'msedgewebview2.exe' },
      { role: 'language-server', ram: 500, name: 'java.exe' },
      { role: 'child-process', ram: 100, name: 'python.exe' },
      { role: 'child-process', ram: 50, name: 'python.exe' },
    ])
    expect(split.app).toBe(500)
    expect(split.stack).toBe(650)
    expect(split.stackBreakdown).toEqual([{ name: 'java.exe', ram: 500 }, { name: 'python.exe', ram: 150 }])
  })
})
