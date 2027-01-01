// @vitest-environment happy-dom
import { beforeEach, expect, it, vi } from 'vitest'
import { loadDocsOpen, saveDocsOpen } from './docsPreference'

const KEY = 'adomnia.codeStudio.contextDocs'
beforeEach(() => localStorage.clear())

it('is closed by default and for the old hidden value', () => {
  expect(loadDocsOpen()).toBe(false)
  localStorage.setItem(KEY, 'hidden')
  expect(loadDocsOpen()).toBe(false)
})

it('remembers an explicit choice', () => {
  saveDocsOpen(true)
  expect(loadDocsOpen()).toBe(true)
  expect(localStorage.getItem(KEY)).toBe('shown')
  saveDocsOpen(false)
  expect(loadDocsOpen()).toBe(false)
  expect(localStorage.getItem(KEY)).toBeNull()
})

it('works without storage', () => {
  const unavailable = () => { throw new Error('denied') }
  vi.stubGlobal('localStorage', { getItem: unavailable, setItem: unavailable, removeItem: unavailable })
  expect(loadDocsOpen()).toBe(false)
  expect(() => { saveDocsOpen(true); saveDocsOpen(false) }).not.toThrow()
  vi.unstubAllGlobals()
})
