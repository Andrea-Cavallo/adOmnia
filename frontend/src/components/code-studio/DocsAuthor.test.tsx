import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { AuthorCard, avatarUrl } from './DocsAuthor'

const entry = { line: 9, hash: '0123456789', author: 'Ada Lovelace', date: '2026-01-02' }

it('accepts only public GitHub identities', () => {
  expect(avatarUrl('id:123')).toBe('https://avatars.githubusercontent.com/u/123?s=80')
  expect(avatarUrl('login:octocat')).toBe('https://github.com/octocat.png?size=80')
  for (const invalid of ['id:0', 'login:../a', 'ada@example.com', 'https://example.com']) expect(avatarUrl(invalid)).toBe('')
})

it('shows author initials without an avatar and avoids attributing local edits', () => {
  const html = renderToStaticMarkup(<AuthorCard entry={entry} />)
  expect(html).toContain('Ada Lovelace')
  expect(html).toContain('>AL<')
  expect(html).not.toContain('<img')
  const local = renderToStaticMarkup(<AuthorCard entry={{ ...entry, hash: '0'.repeat(40) }} />)
  expect(local).toContain('Uncommitted changes')
  expect(local).not.toContain('Ada Lovelace')
})
