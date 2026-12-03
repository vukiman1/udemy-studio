import { useState } from 'react'

export function useHasWatchedRun(isRunning: boolean, hasStarted: boolean): boolean {
  const [hasSeenRunning, setHasSeenRunning] = useState(isRunning)
  if (isRunning && !hasSeenRunning) setHasSeenRunning(true)
  return hasSeenRunning || hasStarted
}
