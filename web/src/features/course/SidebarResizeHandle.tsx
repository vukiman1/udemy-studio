import type { KeyboardEvent, PointerEvent, ReactElement } from 'react'
import {
  DEFAULT_SIDEBAR_WIDTH_PX,
  MAX_SIDEBAR_WIDTH_PX,
  MIN_SIDEBAR_WIDTH_PX,
  sidebarWidthAfterKey,
} from './sidebar-width'

interface SidebarResizeHandleProps {
  readonly width: number
  readonly onResize: (width: number) => void
}

export function SidebarResizeHandle({ width, onResize }: SidebarResizeHandleProps): ReactElement {
  function startDrag(event: PointerEvent<HTMLDivElement>): void {
    event.preventDefault()
    event.currentTarget.focus()
    event.currentTarget.setPointerCapture(event.pointerId)
  }

  function drag(event: PointerEvent<HTMLDivElement>): void {
    if (!event.currentTarget.hasPointerCapture(event.pointerId)) return
    onResize(document.documentElement.clientWidth - event.clientX)
  }

  function resizeByKey(event: KeyboardEvent<HTMLDivElement>): void {
    const next = sidebarWidthAfterKey(event.key, width)
    if (next === undefined) return
    event.preventDefault()
    onResize(next)
  }

  return (
    <div
      role="separator"
      aria-label="Resize contents"
      aria-orientation="vertical"
      aria-valuemin={MIN_SIDEBAR_WIDTH_PX}
      aria-valuemax={MAX_SIDEBAR_WIDTH_PX}
      aria-valuenow={width}
      tabIndex={0}
      className="z-20 col-start-2 row-start-2 w-2 -translate-x-1/2 cursor-col-resize touch-none justify-self-start transition-colors hover:bg-accent/60 focus-visible:bg-accent active:bg-accent max-lg:hidden"
      onPointerDown={startDrag}
      onPointerMove={drag}
      onDoubleClick={() => {
        onResize(DEFAULT_SIDEBAR_WIDTH_PX)
      }}
      onKeyDown={resizeByKey}
    />
  )
}
