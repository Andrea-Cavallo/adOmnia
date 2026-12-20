import { useLayoutEffect, useRef, useState, type ElementType } from 'react'
import { ChevronDown } from 'lucide-react'
import './HubBranchedMenu.css'

export interface BranchLeaf { id: string; label: string; icon: ElementType; current?: boolean; onSelect: () => void }
export interface BranchSection {
  key: string
  label: string
  icon: ElementType
  /** The page the user is on: the rail marker rests here. */
  current?: boolean
  /** A background service of this section is running (mock, proxy, sockets…). */
  running?: boolean
  onSelect?: () => void
  children?: BranchLeaf[]
}

// Tree geometry, in px: rows, trunk x, where rows start, branch curve.
const ROW = 34
const PAD = 6
const TRUNK = 14
const INDENT = 38
const RADIUS = 9
const END = INDENT - 8

const rowY = (k: number) => PAD + k * ROW + ROW / 2
const branchPath = (k: number) => `M ${TRUNK} ${rowY(k) - RADIUS} A ${RADIUS} ${RADIUS} 0 0 0 ${TRUNK + RADIUS} ${rowY(k)} H ${END}`
/** From the top of the trunk down to row k and out along its branch: the highlighted route. */
const routePath = (k: number) => `M ${TRUNK} 0 V ${rowY(k) - RADIUS} A ${RADIUS} ${RADIUS} 0 0 0 ${TRUNK + RADIUS} ${rowY(k)} H ${END}`
const routeLength = (k: number) => rowY(k) - RADIUS + (Math.PI * RADIUS) / 2 + (END - TRUNK - RADIUS)

/** Hub navigation: sections open their primary studio in 1 click, while their chevron folds open the sub-tool tree. */
export function HubBranchedMenu({ sections, label, onExpand }: { sections: BranchSection[]; label: string; onExpand?: () => void }) {
  const [open, setOpen] = useState<string | null>(null)
  const [hot, setHot] = useState<string | null>(null)
  const navRef = useRef<HTMLElement>(null)
  const markerRef = useRef<HTMLSpanElement>(null)
  const heads = useRef(new Map<string, HTMLButtonElement>())

  const hotSection = sections.find(section => section.children?.some(child => child.id === hot))
  const markerKey = (hotSection && open === hotSection.key ? hotSection.key : undefined) ?? sections.find(section => section.current)?.key

  useLayoutEffect(() => {
    const place = () => {
      const marker = markerRef.current
      const head = markerKey ? heads.current.get(markerKey) : undefined
      if (!marker) return
      marker.toggleAttribute('data-on', Boolean(head))
      if (head) marker.style.transform = `translateY(${head.offsetTop + head.offsetHeight / 2 - 9}px)`
    }
    place()
    // Folding sections move the heads below them: follow them while the fold animates.
    const observer = new ResizeObserver(place)
    if (navRef.current) observer.observe(navRef.current)
    return () => observer.disconnect()
  }, [markerKey, open])

  const toggleSection = (sectionKey: string, isOpen: boolean) => {
    setOpen(isOpen ? null : sectionKey)
    if (!isOpen) onExpand?.()
  }

  return (
    <nav ref={navRef} className="hub-tree" aria-label={label} onMouseLeave={() => setHot(null)}>
      <span ref={markerRef} className="hub-tree-marker" aria-hidden="true" />
      {sections.map(section => {
        const Icon = section.icon
        const kids = section.children
        const isOpen = Boolean(kids) && open === section.key
        const height = kids ? PAD * 2 + kids.length * ROW : 0
        return (
          <div key={section.key} className="hub-tree-section" data-open={isOpen || undefined}>
            <div className="hub-tree-head-row">
              <button
                ref={el => { if (el) heads.current.set(section.key, el); else heads.current.delete(section.key) }}
                type="button"
                className="hub-tree-head"
                data-has-children={kids ? 'true' : undefined}
                title={section.label}
                aria-current={section.current ? 'page' : undefined}
                onClick={() => {
                  if (section.onSelect) {
                    section.onSelect()
                    return
                  }
                  if (kids) toggleSection(section.key, isOpen)
                }}
                onContextMenu={kids ? (event) => {
                  event.preventDefault()
                  toggleSection(section.key, isOpen)
                } : undefined}
              >
                <Icon size={20} strokeWidth={1.6} />
                <span className="hub-tree-label">{section.label}</span>
                {section.running && <i className="hub-tree-running" aria-label="running" />}
              </button>
              {kids && (
                <button
                  type="button"
                  className="hub-tree-toggle"
                  aria-expanded={isOpen}
                  aria-controls={`hub-tree-${section.key}`}
                  aria-label={`${section.label} submenu`}
                  title={`${section.label} submenu`}
                  onClick={() => toggleSection(section.key, isOpen)}
                >
                  <ChevronDown className="hub-tree-chevron" size={14} strokeWidth={2} />
                </button>
              )}
            </div>
            {kids && (
              <div className="hub-tree-body">
                <div className="hub-tree-fold">
                  <div id={`hub-tree-${section.key}`} className="hub-tree-rows" style={{ height }} aria-hidden={!isOpen}>
                    <svg className="hub-tree-lines" width={INDENT} height={height} aria-hidden="true">
                      <path className="hub-tree-line" d={`M ${TRUNK} 0 V ${rowY(kids.length - 1) - RADIUS}`} />
                      {kids.map((kid, k) => <path key={kid.id} className="hub-tree-line" d={branchPath(k)} />)}
                      {kids.map((kid, k) => (
                        <path key={`${kid.id}-route`} className="hub-tree-route" d={routePath(k)}
                          style={{ strokeDasharray: routeLength(k), strokeDashoffset: hot === kid.id ? 0 : routeLength(k) }} />
                      ))}
                    </svg>
                    {kids.map(kid => {
                      const KidIcon = kid.icon
                      return (
                        <button
                          key={kid.id}
                          type="button"
                          className="hub-tree-item"
                          data-hot={hot === kid.id || undefined}
                          aria-current={kid.current ? 'page' : undefined}
                          tabIndex={isOpen ? 0 : -1}
                          onMouseEnter={() => setHot(kid.id)}
                          onFocus={() => setHot(kid.id)}
                          onBlur={() => setHot(null)}
                          onClick={kid.onSelect}
                        >
                          <KidIcon size={15} strokeWidth={1.6} />
                          <span className="hub-tree-label">{kid.label}</span>
                        </button>
                      )
                    })}
                  </div>
                </div>
              </div>
            )}
          </div>
        )
      })}
    </nav>
  )
}
