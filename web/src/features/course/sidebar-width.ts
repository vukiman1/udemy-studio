export const DEFAULT_SIDEBAR_WIDTH_PX = 380
export const MIN_SIDEBAR_WIDTH_PX = 300
export const MAX_SIDEBAR_WIDTH_PX = 560
const KEY_STEP_PX = 16

const KEY_DELTAS: Readonly<Record<string, number>> = {
  ArrowLeft: KEY_STEP_PX,
  ArrowRight: -KEY_STEP_PX,
}

export function clampSidebarWidth(width: number): number {
  return Math.min(MAX_SIDEBAR_WIDTH_PX, Math.max(MIN_SIDEBAR_WIDTH_PX, Math.round(width)))
}

export function parseSidebarWidth(stored: string | null): number {
  const width = Number.parseInt(stored ?? '', 10)
  return Number.isNaN(width) ? DEFAULT_SIDEBAR_WIDTH_PX : clampSidebarWidth(width)
}

export function sidebarWidthAfterKey(key: string, width: number): number | undefined {
  const delta = KEY_DELTAS[key]
  return delta === undefined ? undefined : clampSidebarWidth(width + delta)
}
