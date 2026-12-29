import { HardDriveDownload } from 'lucide-react'
import { useState, type ReactElement, type ReactNode } from 'react'
import type { ArchiveDownload, ArchivePlan } from '../../api/types'
import { DialogBody, DialogFooter } from '../../app/Dialog'
import { Button, ButtonVariant } from '../../ui/Button'
import { ChapterPicker } from '../../ui/ChapterPicker'
import { StatTile } from '../../ui/StatTile'
import { formatBytes } from '../compression/format'
import { canDownload, initialDownloads, selectedDownloadBytes } from './archive-selection'

interface DownloadPlanFormProps {
  readonly plan: ArchivePlan
  readonly isStarting: boolean
  readonly onStart: (chapters: readonly string[]) => void
  readonly onDismiss: () => void
  readonly children: ReactNode
}

export function DownloadPlanForm({
  plan,
  isStarting,
  onStart,
  onDismiss,
  children,
}: DownloadPlanFormProps): ReactElement {
  const [selected, setSelected] = useState(() => initialDownloads(plan))
  const downloadBytes = selectedDownloadBytes(plan, selected)
  const fits = downloadBytes <= plan.localFreeBytes

  return (
    <>
      <DialogBody>
        {children}
        <div className="flex flex-wrap gap-3">
          <StatTile
            label="Chapters"
            value={`${String(selected.size)}/${String(plan.downloads.length)}`}
          />
          <StatTile label="To download" value={formatBytes(downloadBytes)} />
          <StatTile label="Free" value={formatBytes(plan.localFreeBytes)} isDanger={!fits} />
        </div>
        <ChapterPicker
          chapters={plan.downloads.map((chapter) => ({
            dir: chapter.dir,
            isDisabled: !canDownload(chapter),
            detail: <DownloadDetail chapter={chapter} />,
          }))}
          selected={selected}
          onChange={setSelected}
        />
      </DialogBody>
      <DialogFooter>
        <Button onClick={onDismiss}>Cancel</Button>
        <Button
          variant={ButtonVariant.Primary}
          icon={HardDriveDownload}
          disabled={!fits || selected.size === 0 || isStarting}
          onClick={() => {
            onStart(plan.downloads.map((chapter) => chapter.dir).filter((dir) => selected.has(dir)))
          }}
        >
          Download
        </Button>
      </DialogFooter>
    </>
  )
}

interface DownloadDetailProps {
  readonly chapter: ArchiveDownload
}

function DownloadDetail({ chapter }: DownloadDetailProps): ReactElement {
  return (
    <>
      {!canDownload(chapter) && <span className="text-danger">{chapter.missingFiles} missing</span>}
      {formatBytes(chapter.sizeBytes)}
    </>
  )
}
