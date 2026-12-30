import type { ReactElement } from 'react'
import type { CompressionRun } from '../../api/types'
import { ProgressBar } from '../../app/ProgressBar'
import { formatRoughDuration } from '../../app/rough-duration'

interface CompressionProgressProps {
  readonly run: CompressionRun
}

export function CompressionProgress({ run }: CompressionProgressProps): ReactElement {
  if (run.state === 'queued')
    return <p className="text-muted">Waiting for another course to finish…</p>
  return (
    <div className="grid gap-3">
      <p className="flex items-baseline justify-between gap-3 text-muted tabular-nums">
        <span className="text-lg">
          <span className="text-[32px] leading-none font-bold text-ink">{run.finished}</span> of{' '}
          {run.total} videos
        </span>
        {run.remainingSeconds !== undefined && (
          <span className="text-sm">About {formatRoughDuration(run.remainingSeconds)} left</span>
        )}
      </p>
      <ProgressBar className="h-2.5 rounded-full" completed={run.finished} total={run.total} />
    </div>
  )
}
