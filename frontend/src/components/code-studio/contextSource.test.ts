import { expect, it } from 'vitest'
import { fileSummary, sourceNotes } from './contextSource'

it('keeps multiline comments next to the correct declaration', () => {
  expect(sourceNotes(['// Read', '// orders', 'func Read() {}'], 3)).toBe('Read\norders')
  expect(sourceNotes(['/**', ' * A user.', ' */', 'class User {}'], 4)).toBe('A user.')
  expect(sourceNotes(['// unrelated', '', 'const x = 1'], 3)).toBe('')
  expect(sourceNotes(['# Calculates tax', 'def tax():'], 2)).toBe('Calculates tax')
})

it('only shows package notes when attached to a package', () => {
  expect(fileSummary(['// Package shop handles orders.', 'package shop'])).toBe('Package shop handles orders.')
  expect(fileSummary(['// copyright', '', 'package shop'])).toBe('')
})
