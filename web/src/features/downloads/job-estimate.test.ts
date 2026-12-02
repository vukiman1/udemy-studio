import { describe, expect, it } from 'vitest'
import { estimateRemainingSeconds } from './job-estimate'

const STARTED_AT = '2026-12-02T08:00:00Z'
const TEN_MINUTES_LATER = Date.parse(STARTED_AT) + 10 * 60 * 1000

function runningJob(pendingSeconds: number, doneSeconds: number) {
  return {
    status: 'running' as const,
    startedAt: STARTED_AT,
    progress: { courseTitle: '', totalLectures: 4, finishedCount: 1, pendingSeconds, doneSeconds },
  }
}

describe('estimateRemainingSeconds', () => {
  it('extrapolates from the video length fetched so far', () => {
    expect(estimateRemainingSeconds(runningJob(1000, 250), TEN_MINUTES_LATER)).toBe(30 * 60)
  })

  it('is unknown before any video is fetched', () => {
    expect(estimateRemainingSeconds(runningJob(1000, 0), TEN_MINUTES_LATER)).toBeUndefined()
  })

  it('is unknown once the job is no longer running', () => {
    const finished = { ...runningJob(1000, 1000), status: 'succeeded' as const }
    expect(estimateRemainingSeconds(finished, TEN_MINUTES_LATER)).toBeUndefined()
  })
})
