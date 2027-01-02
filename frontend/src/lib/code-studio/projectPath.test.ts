import { expect, it } from 'vitest'
import { projectRelativePath } from './projectPath'

it.each([
  ['/shop', '/shop/pay/a.py', 'pay/a.py'],
  ['/shop/', '/shop/a.py', 'a.py'],
  ['/shop', '/shop-old/a.py', null],
  ['/shop', '/shop/', null],
  ['/shop', '', null],
  ['C:\\Shop', 'c:\\shop\\Pay\\a.py', 'Pay/a.py'],
])('%s, %s', (root, path, expected) => expect(projectRelativePath(root, path)).toBe(expected))
