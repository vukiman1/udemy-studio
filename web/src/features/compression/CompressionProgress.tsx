import type { ReactElement } from 'react'
import type { CompressionRun } from '../../api/types'
import { ProgressBar, completionPercent } from '../../app/ProgressBar'
import { formatBytes } from './format'

interface CompressionProgressProps {
  readonly run: CompressionRun
}

const PERCENT = 100

export function CompressionProgress({ run }: CompressionProgressProps): ReactElement {
  if (run.state === 'queued')
    return <p className="text-[13px] text-muted">Waiting for another course to finish…</p>
  const { current } = run
  const currentPercent =
    current === undefined || current.lengthSeconds === 0
      ? 0
      : Math.min(PERCENT, Math.round((current.encodedSeconds / current.lengthSeconds) * PERCENT))
  const overallDone = run.finished * PERCENT + currentPercent
  const overallTotal = run.total * PERCENT

  return (
    <div className="grid gap-2 text-[13px]">
      <p className="flex items-baseline justify-between gap-3">
        <span className="text-[15px] font-semibold">
          Compressing {Math.min(run.finished + 1, run.total)}/{run.total}
        </span>
        <span className="text-muted tabular-nums">
          {completionPercent(overallDone, overallTotal)}%
        </span>
      </p>
      <p className="wrap-anywhere text-muted">
        {current === undefined ? '…' : `${current.chapter} · ${current.lectureTitle}`} (
        {currentPercent}%)
      </p>
      <ProgressBar className="h-2 rounded" completed={overallDone} total={overallTotal} />
      {run.staged > 0 && (
        <p className="text-xs text-muted">{run.staged} compressed and waiting to merge</p>
      )}
      {run.bytesBefore > 0 && (
        <p className="text-xs text-muted">
          {formatBytes(run.bytesBefore)} → {formatBytes(run.bytesAfter)}
        </p>
      )}
    </div>
  )
}
