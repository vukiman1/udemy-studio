import { ChevronRight } from 'lucide-react'
import type { ReactElement } from 'react'
import type { Job } from '../../../api/types'
import { DISPLAY_LOCALE } from '../../../app/display-locale'
import { JOB_STATUS_LABELS } from '../job-list'

const TIME_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  dateStyle: 'medium',
  timeStyle: 'short',
})

interface DownloadHistoryProps {
  readonly jobs: readonly Job[]
  readonly shownId: string
  readonly onShow: (jobId: string) => void
}

export function DownloadHistory({ jobs, shownId, onShow }: DownloadHistoryProps): ReactElement {
  return (
    <details className="group text-[13px]">
      <summary className="flex cursor-pointer list-none items-center gap-1.5 py-1 font-semibold [&::-webkit-details-marker]:hidden">
        <ChevronRight
          className="size-4 text-muted transition-transform group-open:rotate-90"
          aria-hidden="true"
        />
        History
      </summary>
      <ol className="grid gap-1.5 pt-1.5 pl-[22px]" aria-label="History">
        {jobs.map((job) => (
          <li key={job.id} className="flex gap-3">
            <time className="shrink-0 text-muted tabular-nums" dateTime={job.createdAt}>
              {TIME_FORMAT.format(new Date(job.createdAt))}
            </time>
            {job.id === shownId || job.progress.totalLectures === 0 ? (
              <span className={job.id === shownId ? 'font-semibold' : ''}>{describe(job)}</span>
            ) : (
              <button
                type="button"
                className="bg-transparent p-0 text-left text-accent-soft hover:underline"
                onClick={() => {
                  onShow(job.id)
                }}
              >
                {describe(job)}
              </button>
            )}
          </li>
        ))}
      </ol>
    </details>
  )
}

function describe({ status, chapters, progress, failures }: Job): string {
  const { finishedCount, totalLectures } = progress
  return [
    JOB_STATUS_LABELS[status],
    chapters === undefined ? undefined : `chapter ${chapters}`,
    totalLectures === 0 ? undefined : `${String(finishedCount)}/${String(totalLectures)} lectures`,
    failures.length === 0 ? undefined : `${String(failures.length)} failed`,
  ]
    .filter((part) => part !== undefined)
    .join(' · ')
}
