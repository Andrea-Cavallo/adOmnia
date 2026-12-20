import type { JsonDiffModel, JsonDiffRow } from './jsonDiff'

export function flattenXml(input: string): Record<string, string> {
  const trimmed = input.trim()
  if (!trimmed) throw new Error('Invalid XML')
  const doc = new DOMParser().parseFromString(trimmed, 'application/xml')
  const parseErr = doc.querySelector('parsererror')
  if (parseErr || !doc.documentElement || doc.documentElement.tagName === 'parsererror') {
    throw new Error(parseErr?.textContent?.trim() || 'Invalid XML')
  }
  const out: Record<string, string> = {}

  const visit = (node: Element, path: string) => {
    for (const attr of Array.from(node.attributes)) {
      out[`${path}.@${attr.name}`] = attr.value
    }

    const text = Array.from(node.childNodes)
      .filter((child) => child.nodeType === Node.TEXT_NODE)
      .map((child) => child.textContent?.trim() ?? '')
      .filter(Boolean)
      .join(' ')
    if (text) out[`${path}.#text`] = text

    const counts = new Map<string, number>()
    for (const child of Array.from(node.children)) {
      const next = (counts.get(child.tagName) ?? 0) + 1
      counts.set(child.tagName, next)
      visit(child, `${path}/${child.tagName}[${next}]`)
    }

    if (!node.attributes.length && !node.children.length && !text) out[path] = '<empty />'
  }

  visit(doc.documentElement, `/${doc.documentElement.tagName}[1]`)
  return out
}

export function buildXmlDiff(left: string, right: string): JsonDiffModel {
  if (!left.trim() || !right.trim()) return { rows: [], error: '', equal: false }
  try {
    const leftFlat = flattenXml(left)
    const rightFlat = flattenXml(right)
    const paths = [...new Set([...Object.keys(leftFlat), ...Object.keys(rightFlat)])].sort((a, b) => a.localeCompare(b))
    const rows = paths.reduce<JsonDiffRow[]>((acc, path) => {
      const hasLeft = Object.prototype.hasOwnProperty.call(leftFlat, path)
      const hasRight = Object.prototype.hasOwnProperty.call(rightFlat, path)
      if (!hasLeft) acc.push({ path, left: '', right: rightFlat[path], status: 'added' })
      else if (!hasRight) acc.push({ path, left: leftFlat[path], right: '', status: 'removed' })
      else if (leftFlat[path] !== rightFlat[path]) acc.push({ path, left: leftFlat[path], right: rightFlat[path], status: 'changed' })
      return acc
    }, [])
    return { rows, error: '', equal: rows.length === 0 }
  } catch (error) {
    return { rows: [], error: error instanceof Error ? error.message : 'Invalid XML in one or both inputs', equal: false }
  }
}
