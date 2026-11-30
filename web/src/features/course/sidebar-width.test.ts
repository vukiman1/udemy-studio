import { describe, expect, it } from 'vitest'
import {
  DEFAULT_SIDEBAR_WIDTH_PX,
  MAX_SIDEBAR_WIDTH_PX,
  MIN_SIDEBAR_WIDTH_PX,
  parseSidebarWidth,
  sidebarWidthAfterKey,
} from './sidebar-width'

describe('parseSidebarWidth', () => {
  it('keeps a stored width', () => {
    expect(parseSidebarWidth('420')).toBe(420)
  })

  it.each([null, '', 'wide'])('falls back to the default for %j', (stored) => {
    expect(parseSidebarWidth(stored)).toBe(DEFAULT_SIDEBAR_WIDTH_PX)
  })

  it('pulls a stored width back inside the limits', () => {
    expect(parseSidebarWidth('9000')).toBe(MAX_SIDEBAR_WIDTH_PX)
    expect(parseSidebarWidth('10')).toBe(MIN_SIDEBAR_WIDTH_PX)
  })
})

describe('sidebarWidthAfterKey', () => {
  it('widens towards the video on the left arrow and narrows on the right', () => {
    expect(sidebarWidthAfterKey('ArrowLeft', 400)).toBe(416)
    expect(sidebarWidthAfterKey('ArrowRight', 400)).toBe(384)
  })

  it('ignores other keys', () => {
    expect(sidebarWidthAfterKey('Enter', 400)).toBeUndefined()
  })
})
