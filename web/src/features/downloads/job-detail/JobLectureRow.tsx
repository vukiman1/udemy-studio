import type { ReactElement } from 'react'
import { Check, CircleAlert, ExternalLink, LoaderCircle, Minus, RotateCw } from 'lucide-react'
import type { JobDetail } from '../../../api/types'
import { formatRoughDuration } from '../../../app/rough-duration'
import { Button, ButtonSize, ButtonVariant } from '../../../ui/Button'
import { LECTURE_STATE } from './lecture-state'
import { lectureUrl } from './lecture-url'

interface JobLectureRowProps {
  readonly lecture: JobDetail['chapters'][number]['lectures'][number]
  readonly courseUrl: string
  readonly isRetryQueued: boolean
  readonly isRetrying: boolean
  readonly onRetry: () => void
}

export function JobLectureRow({
  lecture,
  courseUrl,
  isRetryQueued,
  isRetrying,
  onRetry,
}: JobLectureRowProps): ReactElement {
  const isFailed = lecture.state === LECTURE_STATE.failed
  const canRetry = isFailed && lecture.isRetryable === true
  const udemyUrl = isFailed && !canRetry ? lectureUrl(courseUrl, lecture.id) : undefined
  return (
    <li className="grid gap-0.5 text-xs">
      <div className="flex items-center gap-2">
        <LectureStateIcon state={lecture.state} />
        <span
          className="min-w-0 flex-1 truncate"
          title={`${String(lecture.number)}. ${lecture.title}`}
        >
          {lecture.number}. {lecture.title}
        </span>
        {lecture.seconds !== undefined && (
          <span className="shrink-0 text-muted tabular-nums">
            {formatRoughDuration(lecture.seconds)}
          </span>
        )}
        {udemyUrl !== undefined && (
          <a
            href={udemyUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex shrink-0 items-center gap-1 text-accent hover:underline"
          >
            <ExternalLink className="size-3.5" aria-hidden="true" />
            Open on Udemy
          </a>
        )}
        {canRetry &&
          (isRetryQueued ? (
            <span className="shrink-0 text-muted">Queued</span>
          ) : (
            <Button
              variant={ButtonVariant.Ghost}
              size={ButtonSize.Small}
              icon={RotateCw}
              isLoading={isRetrying}
              disabled={isRetrying}
              onClick={onRetry}
            >
              Retry
            </Button>
          ))}
      </div>
      {lecture.reason !== undefined && (
        <p className="pl-5.5 wrap-anywhere text-danger">{lecture.reason}</p>
      )}
    </li>
  )
}

interface LectureStateIconProps {
  readonly state: string
}

function LectureStateIcon({ state }: LectureStateIconProps): ReactElement {
  switch (state) {
    case LECTURE_STATE.done:
      return <Check className="size-3.5 shrink-0 text-success" aria-label="Downloaded" />
    case LECTURE_STATE.skipped:
      return <Check className="size-3.5 shrink-0 text-muted" aria-label="Already downloaded" />
    case LECTURE_STATE.active:
      return (
        <LoaderCircle
          className="size-3.5 shrink-0 animate-spin text-accent"
          aria-label="Downloading"
        />
      )
    case LECTURE_STATE.failed:
      return <CircleAlert className="size-3.5 shrink-0 text-danger" aria-label="Failed" />
    default:
      return <Minus className="size-3.5 shrink-0 text-muted" aria-label="Waiting" />
  }
}
