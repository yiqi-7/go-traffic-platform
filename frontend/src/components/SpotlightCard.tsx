import type { CSSProperties, HTMLAttributes, PointerEvent } from 'react'

type SpotlightCardProps = HTMLAttributes<HTMLDivElement> & {
  spotlightColor?: string
  spotlightSize?: number
}

// Adapted from React Bits Spotlight Card. The pointer-following light is kept
// as CSS variables so the component stays small and dependency-free.
export function SpotlightCard({ children, className = '', spotlightColor = '#64f4df', spotlightSize = 260, onPointerMove, onPointerLeave, ...props }: SpotlightCardProps) {
  const handleMove = (event: PointerEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect()
    event.currentTarget.style.setProperty('--spot-x', `${event.clientX - rect.left}px`)
    event.currentTarget.style.setProperty('--spot-y', `${event.clientY - rect.top}px`)
    onPointerMove?.(event)
  }
  const handleLeave = (event: PointerEvent<HTMLDivElement>) => {
    event.currentTarget.style.setProperty('--spot-x', '50%')
    event.currentTarget.style.setProperty('--spot-y', '50%')
    onPointerLeave?.(event)
  }

  return <div {...props} className={`spotlight-card ${className}`} style={{ '--spot-color': spotlightColor, '--spot-size': `${spotlightSize}px`, ...props.style } as CSSProperties} onPointerMove={handleMove} onPointerLeave={handleLeave}>{children}<span className="spotlight-card__wash" aria-hidden="true" /><span className="spotlight-card__rim" aria-hidden="true" /></div>
}
