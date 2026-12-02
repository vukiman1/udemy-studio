import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { LoaderCircle } from 'lucide-react'
import { createJob, useJobDetail } from '../../../api/download-queries'
import { QUERY_KEYS } from '../../../api/queries'
import type { Job } from '../../../api/types'
import { Dialog, DialogBody, DialogFooter, DialogWidth } from '../../../app/Dialog'
import { Button, ButtonVariant } from '../../../ui/Button'
import { upsertJob } from '../job-list'
import { JobChapterList } from './JobChapterList'
import { UnavailableSummary } from './UnavailableSummary'

interface JobDetailDialogProps {
  readonly job: Job
  readonly onClose: () => void
}

export function JobDetailDialog({ job, onClose }: JobDetailDialogProps): ReactElement {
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
      <DialogBody>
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
        {detail.isPending && (
          <p className="flex items-center gap-2 text-muted">
            <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />
            Loading…
          </p>
        )}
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
      <DialogFooter>
        <Button variant={ButtonVariant.Ghost} onClick={onClose}>
          Close
        </Button>
      </DialogFooter>
    </Dialog>
  )
}
