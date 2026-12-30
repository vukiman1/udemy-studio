import { useEffect, type RefObject } from 'react'

const DURATION_MS = 260
const EASING = 'cubic-bezier(0.22, 1, 0.36, 1)'
const SMALLEST_CHANGE_PX = 4

// useSmoothHeight eases a box to its new height whenever its content grows or shrinks, instead of jumping there.
export function useSmoothHeight(
  boxRef: RefObject<HTMLElement | null>,
  contentRef: RefObject<HTMLElement | null>,
): void {
  useEffect(() => {
    const box = boxRef.current
    const content = contentRef.current
    if (box === null || content === null || !('ResizeObserver' in window)) return
    let shown: number | undefined
    let easing: Animation | undefined
    const observer = new ResizeObserver(() => {
      const from = easing?.playState === 'running' ? box.offsetHeight : shown
      easing?.cancel()
      const to = box.offsetHeight
      shown = to
      const isCalm = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      if (from === undefined || isCalm || Math.abs(to - from) < SMALLEST_CHANGE_PX) return
      // Hidden overflow keeps a scrollbar from flashing on the way.
      easing = box.animate(
        [
          { height: `${String(from)}px`, overflowY: 'hidden' },
          { height: `${String(to)}px`, overflowY: 'hidden' },
        ],
        { duration: DURATION_MS, easing: EASING },
      )
    })
    observer.observe(content)
    return () => {
      observer.disconnect()
      easing?.cancel()
    }
  }, [boxRef, contentRef])
}
