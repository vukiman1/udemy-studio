import { Eraser, HardDrive, HardDriveUpload } from 'lucide-react'
import { useState, type ReactElement, type ReactNode } from 'react'
import type { ArchiveChapter, ArchivePlan } from '../../api/types'
import { DialogBody, DialogFooter } from '../../app/Dialog'
import { Button, ButtonVariant } from '../../ui/Button'
import { ChapterPicker } from '../../ui/ChapterPicker'
import { ConfirmBox } from '../../ui/ConfirmBox'
import { StatTile } from '../../ui/StatTile'
import { formatBytes } from '../compression/format'
import {
  chapterCount,
  fitsOnDrive,
  initialSelection,
  isUpToDate,
  selectedLocalBytes,
  selectedPendingBytes,
} from './archive-selection'

interface ArchivePlanFormProps {
  readonly plan: ArchivePlan
  readonly isStarting: boolean
  readonly isRemoving: boolean
  readonly onStart: (chapters: readonly string[]) => void
  readonly onRemove: (chapters: readonly string[]) => void
  readonly onDismiss: () => void
  readonly children: ReactNode
}

export function ArchivePlanForm({
  plan,
  isStarting,
  isRemoving,
  onStart,
  onRemove,
  onDismiss,
  children,
}: ArchivePlanFormProps): ReactElement {
  const [selected, setSelected] = useState(() => initialSelection(plan))
  const pendingBytes = selectedPendingBytes(plan, selected)
  const fits = fitsOnDrive(plan, pendingBytes)
  const isDone = isUpToDate(plan)
  const [isAskingToRemove, setIsAskingToRemove] = useState(false)
  // With all of it on Drive nothing is left to send, so the choice is what to free: all unless some are picked.
  const removable =
    selected.size > 0 ? selected : new Set(plan.chapters.map((chapter) => chapter.dir))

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
          onChange={(chosen) => {
            setSelected(chosen)
            setIsAskingToRemove(false)
          }}
        />
        {isDone && isAskingToRemove && (
          <ConfirmBox
            question={`Remove ${chapterCount(removable.size)} from this machine? The copy on Drive stays.`}
            confirmLabel="Remove"
            onCancel={() => {
              setIsAskingToRemove(false)
            }}
            onConfirm={() => {
              setIsAskingToRemove(false)
              onRemove([...removable])
            }}
          />
        )}
      </DialogBody>
      <DialogFooter>
        <Button onClick={onDismiss}>Cancel</Button>
        {isDone ? (
          <Button
            variant={ButtonVariant.Primary}
            icon={Eraser}
            isLoading={isRemoving}
            disabled={isStarting || isRemoving || isAskingToRemove}
            onClick={() => {
              setIsAskingToRemove(true)
            }}
          >
            {isRemoving
              ? 'Removing…'
              : `Free up ${formatBytes(selectedLocalBytes(plan, removable))}`}
          </Button>
        ) : (
          <Button
            variant={ButtonVariant.Primary}
            icon={HardDriveUpload}
            disabled={!fits || selected.size === 0 || isStarting || isRemoving}
            onClick={() => {
              onStart(
                plan.chapters.map((chapter) => chapter.dir).filter((dir) => selected.has(dir)),
              )
            }}
          >
            Send to Drive
          </Button>
        )}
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
