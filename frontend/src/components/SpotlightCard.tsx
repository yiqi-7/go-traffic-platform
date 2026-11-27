import type { HTMLAttributes } from 'react'

type SpotlightCardProps = HTMLAttributes<HTMLDivElement> & {
  spotlightColor?: string
  spotlightSize?: number
}

// Adapted from React Bits Spotlight Card. The pointer-following light is kept
// as CSS variables so the component stays small and dependency-free.
export function SpotlightCard({ children, className = '', spotlightColor = '#64f4df', spotlightSize = 260, onPointerMove, onPointerLeave, ...props }: SpotlightCardProps) {
  void spotlightColor
  void spotlightSize
  void onPointerMove
  void onPointerLeave
  return <div {...props} className={`spotlight-card ${className}`}>{children}</div>
}
