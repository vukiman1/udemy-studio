import { renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { useHasWatchedRun } from './use-has-watched-run'

describe('useHasWatchedRun', () => {
  it('hides the result of a run that finished before the dialog opened', () => {
    const { result } = renderHook(() => useHasWatchedRun(false, false))
    expect(result.current).toBe(false)
  })

  it('shows the result of a run that was running when the dialog opened', () => {
    const { result, rerender } = renderHook(({ isRunning }) => useHasWatchedRun(isRunning, false), {
      initialProps: { isRunning: true },
    })
    rerender({ isRunning: false })
    expect(result.current).toBe(true)
  })

  it('shows the result of a run started from the dialog even if it finishes before the next poll', () => {
    const { result } = renderHook(() => useHasWatchedRun(false, true))
    expect(result.current).toBe(true)
  })
})
