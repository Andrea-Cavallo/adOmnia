import { expect, it } from 'vitest'
import { fileSummary, javadocInline, sourceNotes } from './contextSource'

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

it('skips annotations between the Javadoc and the declaration', () => {
  const lines = ['/** Routes shipments. */', '@Component', '@Order(1)', 'public class ShipmentRoute {']
  expect(sourceNotes(lines, 4)).toBe('Routes shipments.')
  expect(sourceNotes(['@Component', 'public class X {'], 2)).toBe('')
})

it('renders Javadoc inline tags as Markdown', () => {
  expect(javadocInline('Max {@code 100} items, see {@link Tracking#MAX} or {@link Tracking the tracker}.'))
    .toBe('Max `100` items, see `Tracking#MAX` or the tracker.')
})
