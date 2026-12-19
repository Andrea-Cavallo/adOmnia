import { expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { DriverPicker, RowDetails } from './DatabaseTools'

it('offers only supported connection types', () => {
  const html = renderToStaticMarkup(<DriverPicker close={() => {}} create={() => {}} />)
  for (const name of ['MongoDB', 'PostgreSQL', 'SQLite', 'MySQL', 'Redis']) expect(html).toContain(name)
  expect(html).not.toContain('Db2')
})

it('preserves empty strings, null, false and zero in row details', () => {
  const html = renderToStaticMarkup(<RowDetails row={{ name: '', notes: null, enabled: false, price: 0 }} mongo={false} close={() => {}} />)
  for (const value of ['&quot;&quot;', 'null', 'false', '0']) expect(html).toContain('<dd>' + value + '</dd>')
})

it('renders document text without treating it as markup', () => {
  const html = renderToStaticMarkup(<RowDetails row={{ title: '<b>test</b>' }} mongo close={() => {}} />)
  expect(html).toContain('&lt;b&gt;test&lt;/b&gt;')
})
