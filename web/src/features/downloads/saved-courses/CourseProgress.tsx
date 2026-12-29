import type { ReactElement } from 'react'
import { completionPercent, ProgressBar } from '../../../app/ProgressBar'
import { formatRoughDuration } from '../../../app/rough-duration'
import { jobErrorText } from '../job-error'
import { estimateRemainingSeconds } from '../job-estimate'
import { useNow } from '../use-now'
import { isStopped, type CourseJob } from './course-job'

interface CourseProgressProps {
  readonly courseJob: CourseJob
}

export function CourseProgress({ courseJob }: CourseProgressProps): ReactElement | null {
  const { current, measured, latestAttempt } = courseJob
  const { progress, failures } = measured
  const isRunning = current.status === 'running'
  const isPlanned = progress.totalLectures > 0
  const now = useNow(isRunning)
  const remainingSeconds = estimateRemainingSeconds(current, now)
  const facts = [
    current.chapters === undefined ? undefined : `Chapter ${current.chapters}`,
    isPlanned
      ? `${String(progress.finishedCount)}/${String(progress.totalLectures)} processed`
      : undefined,
    isRunning && !isPlanned ? 'Preparing…' : undefined,
    remainingSeconds === undefined
      ? undefined
      : `About ${formatRoughDuration(remainingSeconds)} left`,
    current.status === 'cancelled' ? 'Cancelled' : undefined,
  ].filter((fact) => fact !== undefined)

  if (facts.length === 0 && failures.length === 0 && latestAttempt.error === undefined) return null

  return (
    <div className="grid gap-1.5 text-xs">
      {isPlanned && current.status !== 'succeeded' && (
        <div className="flex items-center gap-3">
          <ProgressBar
            className="h-2 flex-1 rounded"
            completed={progress.finishedCount}
            total={progress.totalLectures}
          />
          <span className="font-semibold tabular-nums">
            {completionPercent(progress.finishedCount, progress.totalLectures)}%
          </span>
        </div>
      )}
      <p className="text-muted">
        {facts.join(' · ')}
        {failures.length > 0 && (
          <span className="text-danger">
            {facts.length > 0 && ' · '}
            {failures.length} {failures.length === 1 ? 'error' : 'errors'}
          </span>
        )}
      </p>
      {progress.currentLecture !== undefined && isRunning && (
        <p className="wrap-anywhere">
          {progress.currentChapter !== undefined && (
            <span className="text-muted">{progress.currentChapter} · </span>
          )}
          {progress.currentLecture}
        </p>
      )}
      {isStopped(latestAttempt) && latestAttempt.error !== undefined && (
        <p className="wrap-anywhere text-danger" title={latestAttempt.error}>
          {latestAttempt !== current && `Chapter ${latestAttempt.chapters ?? ''}: `}
          {jobErrorText(latestAttempt)}
        </p>
      )}
    </div>
  )
}
