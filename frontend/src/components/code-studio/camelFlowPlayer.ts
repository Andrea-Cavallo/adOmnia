import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import { camelFlowWalk, type CamelFlowEdge, type CamelFlowGraph } from '@/lib/code-studio/camelFlowGraph'

/** Base time a simulated message spends on one edge, at 1× speed. */
const STEP_MILLIS = 850
export const CAMEL_FLOW_SPEEDS = [0.5, 1, 2] as const

export interface CamelFlowPlayState {
  path: CamelFlowEdge[]
  /** Edges already crossed by the simulated message. */
  position: number
  playing: boolean
  speed: number
  stepMs: number
  visitedNodes: ReadonlySet<string>
  visitedEdges: ReadonlySet<string>
  activeEdge: string | null
  activeNode: string | null
  choices: Readonly<Record<string, string>>
}

export interface CamelFlowPlayer extends CamelFlowPlayState {
  play: () => void
  pause: () => void
  step: () => void
  reset: () => void
  setSpeed: (speed: number) => void
  /** Sends the next simulated messages down this edge of a branching node. */
  choose: (nodeId: string, edgeId: string) => void
}

/**
 * "Play" on a route diagram: a simulated message walks the path computed from the source (no running
 * app), one edge per tick. At a choice it takes the branch the user picked, otherwise the first one.
 */
export function useCamelFlowPlayer(graph: CamelFlowGraph): CamelFlowPlayer {
  const [choices, setChoices] = useState<Record<string, string>>({})
  const [rawPosition, setPosition] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [speed, setSpeed] = useState(1)
  const path = useMemo(() => camelFlowWalk(graph, choices), [graph, choices])
  const position = Math.min(rawPosition, path.length)
  const running = playing && position < path.length
  const stepMs = STEP_MILLIS / speed

  useEffect(() => {
    if (!running) return
    const timer = window.setTimeout(() => setPosition((current) => current + 1), position === 0 ? stepMs / 3 : stepMs)
    return () => window.clearTimeout(timer)
  }, [running, position, stepMs])

  const state = useMemo(() => {
    const crossed = path.slice(0, position)
    const visitedEdges = new Set(crossed.map((edge) => edge.id))
    const visitedNodes = new Set(position > 0 || playing ? ['start', ...crossed.map((edge) => edge.target)] : [])
    const last = crossed[crossed.length - 1]
    return { visitedEdges, visitedNodes, activeEdge: last?.id ?? null, activeNode: last?.target ?? (playing ? 'start' : null) }
  }, [path, position, playing])

  const play = useCallback(() => {
    if (position >= path.length) setPosition(0)
    setPlaying(true)
  }, [position, path.length])
  const pause = useCallback(() => setPlaying(false), [])
  const step = useCallback(() => {
    setPlaying(false)
    setPosition((current) => (current >= path.length ? 0 : current + 1))
  }, [path.length])
  const reset = useCallback(() => { setPlaying(false); setPosition(0) }, [])
  const choose = useCallback((nodeId: string, edgeId: string) => {
    setChoices((current) => ({ ...current, [nodeId]: edgeId }))
  }, [])

  return { path, position, playing: running, speed, stepMs, choices, ...state, play, pause, step, reset, setSpeed, choose }
}

export const CamelFlowPlayContext = createContext<CamelFlowPlayer | null>(null)

export function useCamelFlowPlay(): CamelFlowPlayer | null {
  return useContext(CamelFlowPlayContext)
}
