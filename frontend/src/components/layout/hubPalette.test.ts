import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const read = (file: string) => readFileSync(resolve(process.cwd(), 'src/components/layout', file), 'utf8')
const sidebar = read('AppSidebar.css')
const page = read('WelcomePanel.css')

describe('Hub palette', () => {
  it('keeps the text neutral on the sidebar and the page', () => {
    expect(sidebar).toContain('--hub-ink: var(--color-text-1);')
    expect(page).toContain('--hub-ink: var(--color-text-1);')
  })

  it('takes links and focus from the primary (accent) palette', () => {
    expect(page).toContain('--hub-link: var(--color-accent);')
    expect(sidebar).toContain('--hub-accent: var(--color-accent);')
  })
})
