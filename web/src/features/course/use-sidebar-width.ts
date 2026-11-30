import { useEffect, useState } from 'react'
import { clampSidebarWidth, parseSidebarWidth } from './sidebar-width'

const SIDEBAR_WIDTH_STORAGE_KEY = 'udemy-studio.contents-width'

export function useSidebarWidth(): readonly [number, (width: number) => void] {
  const [width, setWidth] = useState(() =>
    parseSidebarWidth(window.localStorage.getItem(SIDEBAR_WIDTH_STORAGE_KEY)),
  )

  useEffect(() => {
    window.localStorage.setItem(SIDEBAR_WIDTH_STORAGE_KEY, String(width))
  }, [width])

  return [
    width,
    (next: number): void => {
      setWidth(clampSidebarWidth(next))
    },
  ] as const
}
