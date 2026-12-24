import type { ReactElement } from 'react'
import type { Job } from '../../../api/types'
import { StatusBadge, StatusTone } from '../../../ui/StatusBadge'
import { JOB_STATUS_LABELS } from '../job-list'
import { isStopped } from './course-job'

interface CourseJobBadgeProps {
  readonly job: Job
  readonly isStopping: boolean
}

export function CourseJobBadge({ job, isStopping }: CourseJobBadgeProps): ReactElement | null {
  if (isStopping) return <StatusBadge tone={StatusTone.Neutral}>Stopping…</StatusBadge>
  if (isStopped(job)) return <StatusBadge tone={StatusTone.Danger}>Stopped</StatusBadge>
  if (job.status === 'succeeded') return null
  const tone = job.status === 'running' ? StatusTone.Accent : StatusTone.Neutral
  return <StatusBadge tone={tone}>{JOB_STATUS_LABELS[job.status]}</StatusBadge>
}
