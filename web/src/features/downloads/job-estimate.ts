import type { Job } from '../../api/types'

const MS_PER_SECOND = 1000

// Extrapolates from the video length fetched so far; unknown until the first lecture is fetched.
export function estimateRemainingSeconds(
  job: Pick<Job, 'status' | 'startedAt' | 'progress'>,
  nowMs: number,
): number | undefined {
  const { pendingSeconds, doneSeconds } = job.progress
  if (job.status !== 'running' || job.startedAt === undefined || doneSeconds === 0) return undefined
  const elapsedSeconds = (nowMs - Date.parse(job.startedAt)) / MS_PER_SECOND
  if (elapsedSeconds <= 0) return undefined
  return Math.round((elapsedSeconds * Math.max(pendingSeconds - doneSeconds, 0)) / doneSeconds)
}
