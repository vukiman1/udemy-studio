import type { ReactElement } from 'react'
import type { ArchiveRun, PublishRun } from '../api/types'
import { formatBytes } from '../features/compression/format'
import { ProgressBar, completionPercent } from './ProgressBar'

interface TransferProgressProps {
  readonly run: ArchiveRun | PublishRun
}

export function TransferProgress({ run }: TransferProgressProps): ReactElement {
  const handledFiles = run.sentFiles + run.skippedFiles
  return (
    <div className="grid gap-2 text-[13px]">
      <p className="flex items-baseline justify-between gap-3">
        <span className="text-[15px] font-semibold">
          {handledFiles}/{run.totalFiles} files
        </span>
        <span className="text-muted tabular-nums">
          {completionPercent(run.sentBytes, run.totalBytes)}%
        </span>
      </p>
      <p className="wrap-anywhere text-muted">{run.failure ?? run.currentFile ?? '…'}</p>
      <ProgressBar className="h-2 rounded" completed={run.sentBytes} total={run.totalBytes} />
      <p className="text-xs text-muted">
        {formatBytes(run.sentBytes)} / {formatBytes(run.totalBytes)}
      </p>
    </div>
  )
}
