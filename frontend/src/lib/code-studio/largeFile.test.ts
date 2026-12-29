import { expect, it } from 'vitest'
import { blockOfLine, cacheBlock, lineNumbers, type LargeFileBlocks } from './largeFile'

it('numbers lines across blocks that start inside a long line', () => {
  const rows = [{ text: 'a', continued: true }, { text: 'b', continued: false }, { text: 'c', continued: true }, { text: 'd', continued: false }]
  expect(lineNumbers({ offset: 9, line: 4, continued: true }, rows)).toEqual([null, 5, null, 6])
  expect(lineNumbers({ offset: 0, line: 1, continued: false }, rows.slice(1))).toEqual([1, null, 2])
})

it('finds the block where a line starts, not one that continues it', () => {
  const starts = [{ offset: 0, line: 1, continued: false }, { offset: 1, line: 3, continued: true }, { offset: 2, line: 3, continued: true }, { offset: 3, line: 9, continued: false }]
  expect([1, 3, 4, 8, 9, 99].map((line) => blockOfLine(starts, line))).toEqual([0, 0, 2, 2, 3, 3])
})

it('keeps a bounded number of blocks, the nearest ones', () => {
  let blocks: LargeFileBlocks = new Map()
  for (let index = 0; index < 100; index++) blocks = cacheBlock(blocks, index, [])
  expect(blocks.size).toBe(24)
  expect(blocks.has(99) && blocks.has(76) && !blocks.has(75)).toBe(true)
})
