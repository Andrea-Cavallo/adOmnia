// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { CodeStudioCommitTree } from './CodeStudioCommitTree'
import { CodeStudioProjectNavigation } from './CodeStudioProjectNavigation'

vi.mock('./CodeStudioFileIcon', () => ({ CodeStudioFileIcon: () => null }))
vi.mock('@/components/ui/ContextMenu', () => ({ ContextMenu: () => null }))

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

it('opens review before the overflow menu and excludes conflicts from group selection', () => {
  const host = document.createElement('div')
  const root = createRoot(host)
  const review = vi.fn(), include = vi.fn(), preview = vi.fn()
  const changes = ['src/a.ts', 'src/nested/b.ts', 'src/c.ts', 'new.ts'].map((relativePath, i) => ({
    relativePath, status: 'M', staged: false, untracked: i === 3, conflicted: i === 2,
  }))
  act(() => root.render(<>
    <CodeStudioProjectNavigation changes={4} onCommand={vi.fn()} onReview={review}>{null}</CodeStudioProjectNavigation>
    <CodeStudioCommitTree changes={changes} selected={new Set(['src/a.ts'])} focused={null} include={include} preview={preview} />
  </>))
  const button = host.querySelector<HTMLButtonElement>('[aria-label="Commit, 4 changed files"]')!
  expect(button.nextElementSibling?.getAttribute('aria-label')).toBe('File navigation actions')
  button.click()
  expect(review).toHaveBeenCalledOnce()
  const group = host.querySelector<HTMLInputElement>('[aria-label="Include group src"]')!
  expect(group.indeterminate).toBe(true)
  act(() => group.click())
  expect(include).toHaveBeenCalledWith(['src/a.ts', 'src/nested/b.ts'], true)
  expect(host.querySelector<HTMLInputElement>('[aria-label="Include src/c.ts"]')?.disabled).toBe(true)
  expect(host.textContent).toContain('Unversioned Files')
  host.querySelector<HTMLButtonElement>('[title="src/nested/b.ts"]')!.click()
  expect(preview).toHaveBeenCalledWith('src/nested/b.ts')
  act(() => root.unmount())
})
