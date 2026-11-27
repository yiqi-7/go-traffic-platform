import { useEffect, useRef } from 'react'

type FluxFieldProps = {
  className?: string
  lineCount?: number
  opacity?: number
  gratingPeriodNm?: number
}

// Adapted from React Bits Flux Lines: a lightweight canvas field keeps the
// reference's flowing magnetic lines without importing its WebGL runtime.
export function FluxField({ className = '', lineCount = 17, opacity = 0.62, gratingPeriodNm = 1500 }: FluxFieldProps) {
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
      const lineSpacing = height / (lineCount + 1)
      const travel = reduceMotion ? 0 : time * 0.00012
      const lampX = width * (pointer.active ? pointer.x : 0.52)
      const lampY = height * (pointer.active ? pointer.y : 0.46)
      for (let line = 0; line < lineCount; line += 1) {
        const baseY = lineSpacing * (line + 1)
        const bend = 12 + (line % 4) * 8
        const proximity = Math.max(0, 1 - Math.abs(baseY - lampY) / (height * 0.75))
        const order = 1 + (line % 3)
        context.beginPath()
        for (let x = -16; x <= width + 16; x += 14) {
          const wave = Math.sin(x * 0.009 + line * 0.55 + travel) * bend
          const secondWave = Math.sin(x * 0.021 - line * 0.32 - travel * 1.7) * (bend * 0.34)
          const pointerBend = Math.exp(-((x - centerX) ** 2) / (width * width * 0.06)) * proximity * 30
          const y = baseY + wave + secondWave + pointerBend
          if (x === -16) context.moveTo(x, y)
          else context.lineTo(x, y)
        }
        const direction = Math.atan2(baseY - lampY, width * 0.5 - lampX)
        const halfVector = Math.cos(direction)
        const wavelength = 380 + Math.min(320, (gratingPeriodNm / 1500) * 320 * Math.abs(halfVector) / order)
        const spectralWeight = Math.min(0.72, proximity * proximity * (line % 4 === 0 ? 0.74 : 0.28))
        const color = spectralColor(wavelength, spectralWeight)
        context.strokeStyle = color
        context.globalAlpha = opacity * (0.28 + proximity * 0.45)
        context.lineWidth = line % 5 === 0 ? 1.5 : 0.75
        context.shadowColor = color
        context.shadowBlur = line % 5 === 0 ? 7 : 2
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
  }, [gratingPeriodNm, lineCount, opacity])

  return <canvas ref={canvasRef} className={`flux-field ${className}`} aria-hidden="true" />
}

function spectralColor(wavelength: number, weight: number) {
  const value = Math.max(380, Math.min(700, wavelength))
  let red = 0
  let green = 0
  let blue = 0
  if (value < 440) { red = -(value - 440) / 60; blue = 1 }
  else if (value < 490) { green = (value - 440) / 50; blue = 1 }
  else if (value < 510) { green = 1; blue = -(value - 510) / 20 }
  else if (value < 580) { red = (value - 510) / 70; green = 1 }
  else if (value < 645) { red = 1; green = -(value - 645) / 65 }
  else { red = 1 }
  const soften = 0.42 + weight * 0.58
  const silver = 220
  const mix = (channel: number) => Math.round(silver * (1 - weight) + channel * 255 * weight * soften)
  return 'rgb(' + mix(red) + ', ' + mix(green) + ', ' + mix(blue) + ')'
}
