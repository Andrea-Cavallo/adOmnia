import { useEffect, useRef } from 'react'
import { createFullscreenShader } from '@/lib/webglFullscreen'
import { BLOOD_FRAGMENT } from './bloodOverlayShader'

const FRAME_MS = 1000 / 30
const RISE_SECONDS = 2.4
const DRAIN_SECONDS = 1.1

/**
 * Blood over the whole IDE while `bleeding`; when it turns false the blood drains and `onDrained` runs, so the
 * owner can unmount it. Purely decorative: it never takes the pointer, draws at 30 fps at most, stops while hidden
 * and is one still frame under reduced motion. Without WebGL2 nothing is drawn.
 */
export function CodeStudioBloodOverlay({ bleeding, onDrained }: { bleeding: boolean; onDrained: () => void }) {
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const target = useRef({ bleeding, onDrained })
  const wakeRef = useRef<() => void>(() => {})

  useEffect(() => {
    target.current = { bleeding, onDrained }
    wakeRef.current()
  }, [bleeding, onDrained])

  useEffect(() => {
    const canvas = canvasRef.current
    const gl = canvas?.getContext('webgl2', { alpha: true, premultipliedAlpha: true, antialias: false, depth: false, stencil: false })
    const shader = gl ? createFullscreenShader(gl, BLOOD_FRAGMENT, 'BloodOverlay') : null
    if (!canvas || !gl || !shader) {
      wakeRef.current = () => { if (!target.current.bleeding) target.current.onDrained() }
      wakeRef.current()
      return undefined
    }
    const uniform = (name: string) => gl.getUniformLocation(shader.program, name)
    const uniforms = { size: uniform('size'), pixelRatio: uniform('pixelRatio'), time: uniform('time'), amount: uniform('amount') }
    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    let frame = 0
    let last = 0
    let elapsed = 0
    let amount = 0

    const draw = () => {
      const { clientWidth, clientHeight } = canvas
      const ratio = Math.min(window.devicePixelRatio || 1, 1.25)
      const width = Math.max(1, Math.round(clientWidth * ratio))
      const height = Math.max(1, Math.round(clientHeight * ratio))
      if (canvas.width !== width || canvas.height !== height) {
        canvas.width = width
        canvas.height = height
        gl.viewport(0, 0, width, height)
      }
      gl.uniform2f(uniforms.size, clientWidth, clientHeight)
      gl.uniform1f(uniforms.pixelRatio, ratio)
      gl.uniform1f(uniforms.time, elapsed)
      gl.uniform1f(uniforms.amount, amount * amount * (3 - 2 * amount))
      gl.drawArrays(gl.TRIANGLES, 0, 3)
    }

    const tick = (now: number) => {
      frame = requestAnimationFrame(tick)
      if (now - last < FRAME_MS) return
      const delta = last ? Math.min(0.1, (now - last) / 1000) : 0
      last = now
      elapsed += delta
      amount = target.current.bleeding ? Math.min(1, amount + delta / RISE_SECONDS) : Math.max(0, amount - delta / DRAIN_SECONDS)
      draw()
      if (amount > 0 || target.current.bleeding) return
      cancelAnimationFrame(frame)
      frame = 0
      target.current.onDrained()
    }

    const wake = () => {
      // A panel in the background has no size: nothing to draw, and a stopped run has nothing left to drain.
      const hidden = document.hidden || canvas.clientWidth === 0
      if (!target.current.bleeding && (hidden || reducedMotion)) { target.current.onDrained(); return }
      if (hidden || reducedMotion) {
        cancelAnimationFrame(frame)
        frame = 0
        if (!hidden) { amount = 1; elapsed = 20; draw() }
        return
      }
      if (frame) return
      last = 0
      frame = requestAnimationFrame(tick)
    }
    wakeRef.current = wake
    const resize = new ResizeObserver(wake) // also fires when the panel is hidden or shown again
    resize.observe(canvas)
    document.addEventListener('visibilitychange', wake)
    wake()

    return () => {
      wakeRef.current = () => {}
      cancelAnimationFrame(frame)
      resize.disconnect()
      document.removeEventListener('visibilitychange', wake)
      shader.dispose()
    }
  }, [])

  return <canvas ref={canvasRef} aria-hidden="true" data-testid="blood-overlay" className="pointer-events-none fixed inset-0 z-[300] h-full w-full" />
}
