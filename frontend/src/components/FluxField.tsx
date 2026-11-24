import { useEffect, useRef } from 'react'

type FluxFieldProps = {
  className?: string
  colors?: string[]
  lineCount?: number
  opacity?: number
}

// Adapted from React Bits Flux Lines: a lightweight canvas field keeps the
// reference's flowing magnetic lines without importing its WebGL runtime.
export function FluxField({ className = '', colors = ['#62f4df', '#4da6ff', '#f4b36a'], lineCount = 17, opacity = 0.62 }: FluxFieldProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null)

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas) return undefined
    const context = canvas.getContext('2d')
    if (!context) return undefined
    const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    const pointer = { x: 0.52, y: 0.5, active: false }
    let frame = 0
    let width = 1
    let height = 1
    let time = 0

    const resize = () => {
      const rect = canvas.getBoundingClientRect()
      const dpr = Math.min(window.devicePixelRatio || 1, 2)
      width = Math.max(1, rect.width)
      height = Math.max(1, rect.height)
      canvas.width = Math.round(width * dpr)
      canvas.height = Math.round(height * dpr)
      context.setTransform(dpr, 0, 0, dpr, 0, 0)
    }

    const draw = () => {
      context.clearRect(0, 0, width, height)
      const centerX = width * (pointer.active ? pointer.x : 0.52)
      const centerY = height * (pointer.active ? pointer.y : 0.5)
      const lineSpacing = height / (lineCount + 1)
      const travel = reduceMotion ? 0 : time * 0.00012
      for (let line = 0; line < lineCount; line += 1) {
        const baseY = lineSpacing * (line + 1)
        const color = colors[line % colors.length]
        const bend = 12 + (line % 4) * 8
        const proximity = Math.max(0, 1 - Math.abs(baseY - centerY) / (height * 0.75))
        context.beginPath()
        for (let x = -16; x <= width + 16; x += 14) {
          const wave = Math.sin(x * 0.009 + line * 0.55 + travel) * bend
          const secondWave = Math.sin(x * 0.021 - line * 0.32 - travel * 1.7) * (bend * 0.34)
          const pointerBend = Math.exp(-((x - centerX) ** 2) / (width * width * 0.06)) * proximity * 30
          const y = baseY + wave + secondWave + pointerBend
          if (x === -16) context.moveTo(x, y)
          else context.lineTo(x, y)
        }
        context.strokeStyle = color
        context.globalAlpha = opacity * (0.32 + proximity * 0.48)
        context.lineWidth = line % 5 === 0 ? 1.5 : 0.75
        context.shadowColor = color
        context.shadowBlur = line % 5 === 0 ? 9 : 4
        context.stroke()
      }
      context.globalAlpha = 1
      context.shadowBlur = 0
    }

    const tick = (now: number) => {
      time = now
      draw()
      if (!reduceMotion) frame = requestAnimationFrame(tick)
    }
    const onMove = (event: PointerEvent) => {
      const rect = canvas.getBoundingClientRect()
      pointer.x = (event.clientX - rect.left) / rect.width
      pointer.y = (event.clientY - rect.top) / rect.height
      pointer.active = true
    }
    const onLeave = () => { pointer.active = false }

    resize()
    draw()
    window.addEventListener('resize', resize)
    canvas.addEventListener('pointermove', onMove)
    canvas.addEventListener('pointerleave', onLeave)
    if (!reduceMotion) frame = requestAnimationFrame(tick)
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('resize', resize)
      canvas.removeEventListener('pointermove', onMove)
      canvas.removeEventListener('pointerleave', onLeave)
    }
  }, [colors, lineCount, opacity])

  return <canvas ref={canvasRef} className={`flux-field ${className}`} aria-hidden="true" />
}
