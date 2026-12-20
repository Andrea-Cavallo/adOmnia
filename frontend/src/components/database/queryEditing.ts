/** Clauses that start a new line when a SQL statement is laid out. Longest first, so "ORDER BY" wins over "OR". */
const CLAUSES = [
  'UNION ALL', 'GROUP BY', 'ORDER BY', 'LEFT JOIN', 'RIGHT JOIN', 'INNER JOIN', 'FULL JOIN', 'CROSS JOIN',
  'INSERT INTO', 'DELETE FROM', 'SELECT', 'FROM', 'WHERE', 'HAVING', 'LIMIT', 'OFFSET', 'JOIN', 'UNION',
  'VALUES', 'UPDATE', 'SET', 'RETURNING',
]
const CLAUSE_RE = new RegExp(`\\b(${CLAUSES.map((c) => c.replace(' ', '\\s+')).join('|')})\\b`, 'gi')

/**
 * Puts each top-level SQL clause on its own line and trims trailing blanks.
 * Text inside quotes ('…', "…", `…`, [T-SQL], $$Postgres$$) and comments is never touched.
 */
export function formatSqlLayout(sql: string): string {
  let out = ''
  let plain = ''
  const flush = () => {
    const done = out
    out += plain.replace(CLAUSE_RE, (m, _c, offset: number, whole: string) => {
      const keyword = m.replace(/\s+/g, ' ').toUpperCase()
      const lineStart = /(^|\n)[ \t]*$/.test(done + whole.slice(0, offset))
      return lineStart ? keyword : `\n${keyword}`
    })
    plain = ''
  }
  for (let i = 0; i < sql.length; i++) {
    const ch = sql[i]
    const two = sql.slice(i, i + 2)
    let end = -1
    const dollar = ch === '$' ? /^\$(?:[A-Za-z_]\w*)?\$/.exec(sql.slice(i)) : null
    if (ch === "'" || ch === '"' || ch === '`' || ch === '[') {
      // '[' is a T-SQL quoted identifier ([order by]); in other dialects it only wraps array indexes.
      const close = ch === '[' ? ']' : ch
      end = i + 1
      while (end < sql.length && sql[end] !== close) end++
    } else if (dollar) {
      // Postgres dollar-quoted body ($$ … $$ or $fn$ … $fn$): function code keeps its own layout.
      end = sql.indexOf(dollar[0], i + dollar[0].length)
      end = end < 0 ? sql.length - 1 : end + dollar[0].length - 1
    } else if (two === '--') {
      end = sql.indexOf('\n', i)
      if (end < 0) end = sql.length
      end--
    } else if (two === '/*') {
      end = sql.indexOf('*/', i + 2)
      end = end < 0 ? sql.length : end + 1
    }
    if (end < 0) { plain += ch; continue }
    flush()
    out += sql.slice(i, end + 1)
    i = end
  }
  flush()
  return out
    .split('\n')
    .map((line) => line.trimEnd())
    .filter((line, i, lines) => line !== '' || (i > 0 && lines[i - 1] !== ''))
    .join('\n')
    .trim()
}
