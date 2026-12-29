import type { ReactElement } from 'react'
import { formatGigabytes } from './format-gigabytes'
import { ProgressBar } from './ProgressBar'

interface StorageUsageMeterProps {
  readonly usedBytes: number
  readonly quotaBytes: number
}

export function StorageUsageMeter({ usedBytes, quotaBytes }: StorageUsageMeterProps): ReactElement {
  return (
    <span className="flex items-center gap-2.5">
      <ProgressBar className="h-1.5 w-24 rounded-full" completed={usedBytes} total={quotaBytes} />
      <span className="tabular-nums">
        {formatGigabytes(usedBytes)} / {formatGigabytes(quotaBytes)} GB
      </span>
    </span>
  )
}
