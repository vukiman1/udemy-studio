import { useMutation, useQueryClient } from '@tanstack/react-query'
import { cancelJob, createJob } from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import type { Job } from '../../../api/types'
import { isActive, upsertJob } from '../job-list'
import { isStopped } from './course-job'

interface CourseJobActions {
  readonly activeJob: Job | undefined
  readonly stoppedJob: Job | undefined
  readonly isStopping: boolean
  readonly isResuming: boolean
  readonly error: Error | null
  readonly cancel: (jobId: string) => void
  readonly resume: (stopped: Job) => void
}

export function useCourseJobActions(courseUrl: string, job: Job | undefined): CourseJobActions {
  const queryClient = useQueryClient()
  const cancel = useMutation({ mutationFn: cancelJob })
  const resume = useMutation({
    mutationFn: (stopped: Job) =>
      createJob({
        courseUrl,
        ...(stopped.chapters === undefined ? {} : { chapters: stopped.chapters }),
      }),
    onSuccess: (queued) => {
      queryClient.setQueryData<Job[]>(QUERY_KEYS.jobs, (current) =>
        current?.some((job) => job.id === queued.id) ? current : upsertJob(current ?? [], queued),
      )
    },
  })
  const activeJob = job !== undefined && isActive(job) ? job : undefined
  const stoppedJob = job !== undefined && isStopped(job) ? job : undefined
  const isCancelTarget = activeJob !== undefined && cancel.variables === activeJob.id
  const isResumeTarget = stoppedJob !== undefined && resume.variables?.id === stoppedJob.id

  return {
    activeJob,
    stoppedJob,
    isStopping: isCancelTarget && !cancel.isError,
    isResuming: resume.isPending,
    error: (isCancelTarget ? cancel.error : null) ?? (isResumeTarget ? resume.error : null),
    cancel: cancel.mutate,
    resume: resume.mutate,
  }
}
