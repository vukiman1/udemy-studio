import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { createJob, useJobDetail } from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import type { Job } from '../../../api/types'
import { Dialog, DialogBody, DialogHeader, DialogWidth } from '../../../app/Dialog'
import { DialogSkeleton } from '../../../app/DialogSkeleton'
import { upsertJob } from '../job-list'
import { DownloadHistory } from './DownloadHistory'
import { JobChapterList } from './JobChapterList'
import { UnavailableSummary } from './UnavailableSummary'

interface JobDetailDialogProps {
  readonly job: Job
  readonly attempts: readonly Job[]
  readonly onShowAttempt: (jobId: string) => void
  readonly onClose: () => void
}

export function JobDetailDialog({
  job,
  attempts,
  onShowAttempt,
  onClose,
}: JobDetailDialogProps): ReactElement {
  const queryClient = useQueryClient()
  const detail = useJobDetail(job.id, job.status)
  const [retryQueued, setRetryQueued] = useState<ReadonlySet<number>>(new Set())
  const retry = useMutation({
    mutationFn: (chapterIndex: number) =>
      createJob({ courseUrl: job.courseUrl, chapters: String(chapterIndex) }),
    onSuccess: (queued, chapterIndex) => {
      queryClient.setQueryData<Job[]>(QUERY_KEYS.jobs, (current) =>
        upsertJob(current ?? [], queued),
      )
      setRetryQueued((current) => new Set(current).add(chapterIndex))
    },
  })

  return (
    <Dialog
      label={`Download detail: ${job.progress.courseTitle || job.courseUrl}`}
      width={DialogWidth.Wide}
      onClose={onClose}
    >
      <DialogHeader
        title={job.progress.courseTitle || job.courseUrl}
        detail={
          <a
            className="wrap-anywhere hover:underline"
            href={job.courseUrl}
            target="_blank"
            rel="noreferrer"
          >
            {job.courseUrl}
          </a>
        }
        onClose={onClose}
      />
      <DialogBody>
        {attempts.length > 1 && (
          <DownloadHistory jobs={attempts} shownId={job.id} onShow={onShowAttempt} />
        )}
        {detail.data !== undefined && <UnavailableSummary detail={detail.data} />}
        {detail.data !== undefined && (
          <JobChapterList
            detail={detail.data}
            courseUrl={job.courseUrl}
            retryQueued={retryQueued}
            retryingChapter={retry.isPending ? retry.variables : undefined}
            onRetry={retry.mutate}
          />
        )}
        {detail.isPending && <DialogSkeleton label="Loading…" hasChapters />}
        {detail.isError && (
          <p className="text-[13px] text-danger" role="alert">
            {detail.error.message}
          </p>
        )}
        {retry.isError && (
          <p className="text-[13px] text-danger" role="alert">
            {retry.error.message}
          </p>
        )}
      </DialogBody>
    </Dialog>
  )
}
