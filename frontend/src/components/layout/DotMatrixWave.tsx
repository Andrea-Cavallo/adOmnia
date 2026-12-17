import { useEffect, useRef } from 'react'

const SPACING = 10
const RADIUS = 0.9
const BASE_ALPHA = 0.08
const PEAK_ALPHA = 0.5
const CYCLE_SECONDS = 10
const WAVELENGTH = 320
const FRAME_MS = 1000 / 30
// Diagonal travel, top-left to bottom-right.
const DIR_X = Math.cos(Math.PI / 6)
const DIR_Y = Math.sin(Math.PI / 6)

/** Brightness of the travelling band at a dot (0..1): a narrow cosine crest, periodic so the loop never resets. */
export function waveAt(x: number, y: number, seconds: number): number {
  const phase = (x * DIR_X + y * DIR_Y) / WAVELENGTH - seconds / CYCLE_SECONDS
  return (0.5 + 0.5 * Math.cos(2 * Math.PI * phase)) ** 6
}

/**
 * Decorative dot matrix with a slow wave of light. Colour comes from CSS `color`
 * (the Hub ink, so it follows every skin and the custom accent); edges fade via a CSS mask.
 * Pauses while hidden or off screen and stays still under reduced motion.
 */
export function DotMatrixWave({ className }: { className?: string }) {
  const canvasRef = useRef<HTMLCanvasElement>(null)

  useEffect(() => {
    const canvas = canvasRef.current
    const ctx = canvas?.getContext('2d')
    if (!canvas || !ctx) return
    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    let frame = 0
    let last = 0
    let elapsed = 0
    let visible = true
    let color = ''
    let width = 0
    let height = 0

    const fit = () => {
      const box = canvas.getBoundingClientRect()
      const ratio = Math.min(window.devicePixelRatio || 1, 2)
      width = box.width
      height = box.height
      canvas.width = Math.max(1, Math.round(width * ratio))
      canvas.height = Math.max(1, Math.round(height * ratio))
      ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
    }

    const draw = () => {
      ctx.clearRect(0, 0, width, height)
      ctx.fillStyle = color
      for (let y = SPACING / 2; y < height; y += SPACING) {
        for (let x = SPACING / 2; x < width; x += SPACING) {
          const lit = reducedMotion ? 0 : waveAt(x, y, elapsed)
          ctx.globalAlpha = BASE_ALPHA + (PEAK_ALPHA - BASE_ALPHA) * lit
          ctx.beginPath()
          ctx.arc(x, y, RADIUS + 0.3 * lit, 0, Math.PI * 2)
          ctx.fill()
        }
      }
    }

    const tick = (now: number) => {
      frame = 0
      if (!visible || document.hidden) return
      frame = requestAnimationFrame(tick)
      if (now - last < FRAME_MS) return
      elapsed += last ? Math.min(0.1, (now - last) / 1000) : 0
      last = now
      draw()
    }
    const wake = () => {
      last = 0
      if (reducedMotion) draw()
      else if (!frame) frame = requestAnimationFrame(tick)
    }
    // Theme or accent changed: re-read the colour, keep the wave where it is.
    const onTheme = () => { color = getComputedStyle(canvas).color; draw() }

    const intersection = new IntersectionObserver((entries) => {
      visible = entries.some((entry) => entry.isIntersecting)
      if (visible) wake()
    })
    intersection.observe(canvas)
    const resize = new ResizeObserver(() => { fit(); draw() })
    resize.observe(canvas)
    document.addEventListener('visibilitychange', wake)
    // Skins toggle classes on <html>, custom accents write inline tokens: both mean a new colour.
    const theme = new MutationObserver(onTheme)
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'style', 'data-theme'] })
    fit()
    onTheme()
    wake()

    return () => {
      cancelAnimationFrame(frame)
      intersection.disconnect()
      resize.disconnect()
      document.removeEventListener('visibilitychange', wake)
      theme.disconnect()
    }
  }, [])

  return <canvas ref={canvasRef} className={className} aria-hidden="true" />
}
