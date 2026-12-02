import type { ReactElement } from 'react'
import type { JobDetail } from '../../../api/types'
import { LECTURE_STATE } from './lecture-state'

interface UnavailableSummaryProps {
  readonly detail: JobDetail
}

export function UnavailableSummary({ detail }: UnavailableSummaryProps): ReactElement | null {
  const missingCount = detail.chapters
    .flatMap((chapter) => chapter.lectures)
    .filter(
      (lecture) => lecture.state === LECTURE_STATE.failed && lecture.isRetryable === false,
    ).length
  if (missingCount === 0) return null
  return (
    <p className="text-[13px] text-danger" role="status">
      {missingCount} {missingCount === 1 ? 'video' : 'videos'} missing: not downloadable
    </p>
  )
}
