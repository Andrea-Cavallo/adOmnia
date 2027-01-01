import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Theme } from '@/stores/themes'

const mocks = vi.hoisted(() => ({
  getBuiltinThemes: vi.fn(),
  getExtendedBuiltinThemes: vi.fn(),
  getThemes: vi.fn(),
  scanProjectThemesDirectory: vi.fn(),
  scanSkinsDirectory: vi.fn(),
  loadPluginSkins: vi.fn(),
}))

vi.mock('@/lib/themes-api', () => ({
  getBuiltinThemes: mocks.getBuiltinThemes,
  getExtendedBuiltinThemes: mocks.getExtendedBuiltinThemes,
  getThemes: mocks.getThemes,
  scanProjectThemesDirectory: mocks.scanProjectThemesDirectory,
  scanSkinsDirectory: mocks.scanSkinsDirectory,
}))

vi.mock('@/lib/pluginSkins', () => ({
  loadPluginSkins: mocks.loadPluginSkins,
}))

import { dedupeThemes, inferThemeMode, loadAvailableThemes } from './themeCatalog'

function makeTheme(id: string, overrides: Partial<Theme> = {}): Theme {
  return {
    id,
    name: id,
    author: 'test',
    version: '1.0.0',
    description: '',
    colors: {},
    fonts: { sans: 'sans', mono: 'mono', serif: 'serif' },
    spacing: {},
    radii: {},
    shadows: {},
    meta: {},
    createdAt: '',
    updatedAt: '',
    ...overrides,
  }
}

beforeEach(() => {
  vi.resetAllMocks()
  for (const mock of Object.values(mocks)) mock.mockResolvedValue([])
})

describe('theme catalog', () => {
  it('deduplicates by id, keeps the last definition and skips entries without id', () => {
    const themes = dedupeThemes([
      makeTheme('shared', { name: 'first' }),
      makeTheme('', { name: 'invalid' }),
      makeTheme('other'),
      makeTheme('shared', { name: 'last' }),
    ])

    expect(themes.map(theme => theme.id)).toEqual(['shared', 'other'])
    expect(themes[0].name).toBe('last')
  })

  it('loads every theme source and lets plugin skins replace duplicate ids', async () => {
    mocks.getBuiltinThemes.mockResolvedValue([makeTheme('builtin'), makeTheme('shared', { name: 'builtin' })])
    mocks.getExtendedBuiltinThemes.mockResolvedValue([makeTheme('extended')])
    mocks.scanProjectThemesDirectory.mockResolvedValue([makeTheme('project')])
    mocks.getThemes.mockResolvedValue([makeTheme('user')])
    mocks.scanSkinsDirectory.mockResolvedValue([makeTheme('skin')])
    mocks.loadPluginSkins.mockResolvedValue([makeTheme('plugin'), makeTheme('shared', { name: 'plugin' })])

    const themes = await loadAvailableThemes()

    expect(themes.map(theme => theme.id)).toEqual(['builtin', 'shared', 'extended', 'project', 'user', 'skin', 'plugin'])
    expect(themes.find(theme => theme.id === 'shared')?.name).toBe('plugin')
    for (const mock of Object.values(mocks)) expect(mock).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['a missing theme', undefined, 'dark'],
    ['a null theme', null, 'dark'],
    ['explicit dark metadata', makeTheme('x', { meta: { mode: 'dark' }, colors: { 'surface-0': '#fff' } }), 'dark'],
    ['explicit light metadata', makeTheme('x', { meta: { mode: 'light' }, colors: { 'surface-0': '#000' } }), 'light'],
    ['a light id', makeTheme('my-light-theme'), 'light'],
    ['a light name', makeTheme('x', { name: 'Custom Light' }), 'light'],
    ['a short light hex color', makeTheme('x', { colors: { 'surface-0': '#fff' } }), 'light'],
    ['a dark hex color', makeTheme('x', { colors: { 'surface-0': '#000000' } }), 'dark'],
    ['a hex color above the luminance threshold', makeTheme('x', { colors: { 'surface-0': '#949494' } }), 'light'],
    ['a hex color below the luminance threshold', makeTheme('x', { colors: { 'surface-0': '#939393' } }), 'dark'],
    ['a light oklch color', makeTheme('x', { colors: { 'surface-0': 'oklch(70% 0.1 20)' } }), 'light'],
    ['a dark oklch color', makeTheme('x', { colors: { 'surface-0': 'oklch(40% 0.1 20)' } }), 'dark'],
    ['a light rgb color', makeTheme('x', { colors: { 'surface-0': 'rgb(255, 255, 255)' } }), 'light'],
    ['a dark rgb color', makeTheme('x', { colors: { 'surface-0': 'rgb(0, 0, 0)' } }), 'dark'],
    ['an unknown color format', makeTheme('x', { colors: { 'surface-0': 'transparent' } }), 'dark'],
  ] as Array<[string, Theme | null | undefined, 'dark' | 'light']>)('infers dark or light from %s', (_label, theme, expected) => {
    expect(inferThemeMode(theme)).toBe(expected)
  })
})
