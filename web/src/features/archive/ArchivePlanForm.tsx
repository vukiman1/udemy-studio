import { HardDrive, HardDriveUpload } from 'lucide-react'
import { useState, type ReactElement, type ReactNode } from 'react'
import type { ArchiveChapter, ArchivePlan } from '../../api/types'
import { DialogBody, DialogFooter } from '../../app/Dialog'
import { Button, ButtonVariant } from '../../ui/Button'
import { ChapterPicker } from '../../ui/ChapterPicker'
import { StatTile } from '../../ui/StatTile'
import { formatBytes } from '../compression/format'
import {
  fitsOnDrive,
  initialSelection,
  isUpToDate,
  selectedPendingBytes,
} from './archive-selection'

interface ArchivePlanFormProps {
  readonly plan: ArchivePlan
  readonly isStarting: boolean
  readonly onStart: (chapters: readonly string[]) => void
  readonly onDismiss: () => void
  readonly children: ReactNode
}

export function ArchivePlanForm({
  plan,
  isStarting,
  onStart,
  onDismiss,
  children,
}: ArchivePlanFormProps): ReactElement {
  const [selected, setSelected] = useState(() => initialSelection(plan))
  const pendingBytes = selectedPendingBytes(plan, selected)
  const fits = fitsOnDrive(plan, pendingBytes)
  const isDone = isUpToDate(plan)

  return (
    <>
      <DialogBody>
        {children}
        <div className="flex flex-wrap gap-3">
          <StatTile
            label="Chapters"
            value={`${String(selected.size)}/${String(plan.chapters.length)}`}
          />
          <StatTile label="To send" value={formatBytes(pendingBytes)} />
          {plan.freeBytes !== undefined && (
            <StatTile label="Free" value={formatBytes(plan.freeBytes)} isDanger={!fits} />
          )}
        </div>
        <ChapterPicker
          chapters={plan.chapters.map((chapter) => ({
            dir: chapter.dir,
            detail: <ChapterDetail chapter={chapter} />,
          }))}
          selected={selected}
          onChange={setSelected}
        />
      </DialogBody>
      <DialogFooter>
        <Button onClick={onDismiss}>Cancel</Button>
        <Button
          variant={ButtonVariant.Primary}
          icon={HardDriveUpload}
          disabled={isDone || !fits || selected.size === 0 || isStarting}
          onClick={() => {
            onStart(plan.chapters.map((chapter) => chapter.dir).filter((dir) => selected.has(dir)))
          }}
        >
          {isDone ? 'Up to date' : 'Send to Drive'}
        </Button>
      </DialogFooter>
    </>
  )
}

interface ChapterDetailProps {
  readonly chapter: ArchiveChapter
}

function ChapterDetail({ chapter }: ChapterDetailProps): ReactElement {
  return (
    <>
      {chapter.archived && (
        <HardDrive className="size-3.5 text-accent-soft" aria-label="On Drive" />
      )}
      {chapter.changed && <span className="text-accent-soft">Changed</span>}
      {formatBytes(chapter.changed ? chapter.pendingBytes : chapter.sizeBytes)}
    </>
  )
}
