import type { ReactElement } from 'react'
import { DISPLAY_LOCALE } from '../../../app/display-locale'
import { ProgressBar } from '../../../app/ProgressBar'
import { formatRoughDuration } from '../../../app/rough-duration'
import { jobErrorText } from '../job-error'
import { estimateRemainingSeconds } from '../job-estimate'
import { isActive } from '../job-list'
import { useNow } from '../../../app/use-now'
import { isStopped, type CourseJob } from './course-job'

const DATE_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, { dateStyle: 'medium' })

interface CourseProgressProps {
  readonly courseJob: CourseJob | undefined
}

export function CourseProgress({ courseJob }: CourseProgressProps): ReactElement {
  const now = useNow(courseJob?.current.status === 'running')
  if (courseJob === undefined) return <p className="text-xs text-muted">Not downloaded yet</p>
  const { current, measured, latestAttempt } = courseJob
  const { progress, failures } = measured
  const { finishedCount, totalLectures } = progress
  const isRunning = current.status === 'running'
  const isDone = current.status === 'succeeded'
  const isPlanned = totalLectures > 0
  const remainingSeconds = estimateRemainingSeconds(current, now)
  const lectures = isDone
    ? `${String(totalLectures)} lectures`
    : `${String(finishedCount)} / ${String(totalLectures)} lectures`
  const facts = [
    current.chapters === undefined ? undefined : `Chapter ${current.chapters}`,
    isPlanned ? lectures : undefined,
    isRunning && !isPlanned ? 'Preparing…' : undefined,
    remainingSeconds === undefined
      ? undefined
      : `About ${formatRoughDuration(remainingSeconds)} left`,
    isActive(current) ? undefined : DATE_FORMAT.format(new Date(current.createdAt)),
  ].filter((fact) => fact !== undefined)

  return (
    <div className="grid gap-1.5 text-xs">
      {isPlanned && !isDone && <ProgressBar completed={finishedCount} total={totalLectures} />}
      <p className="text-muted tabular-nums">
        {facts.join(' · ')}
        {failures.length > 0 && (
          <span className="text-danger">
            {facts.length > 0 && ' · '}
            {failures.length} failed
          </span>
        )}
      </p>
      {isStopped(latestAttempt) && latestAttempt.error !== undefined && (
        <p className="wrap-anywhere text-danger" title={latestAttempt.error}>
          {latestAttempt !== current && `Chapter ${latestAttempt.chapters ?? ''}: `}
          {jobErrorText(latestAttempt)}
        </p>
      )}
    </div>
  )
}
