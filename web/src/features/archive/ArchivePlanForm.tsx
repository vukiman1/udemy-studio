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
  canRemove,
  chapterCount,
  fitsOnDrive,
  needsSending,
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

// A choice holds either chapters to send or chapters to free: picking one locks those of the other kind.
export function ArchivePlanForm({
  plan,
  isStarting,
  isRemoving,
  onStart,
  onRemove,
  onDismiss,
  children,
}: ArchivePlanFormProps): ReactElement {
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const [isConfirming, setIsConfirming] = useState(false)
  const toSend = plan.chapters.filter(needsSending)
  const toFree = plan.chapters.filter(canRemove)
  const isFreeing = toSend.length === 0 || toFree.some((chapter) => selected.has(chapter.dir))
  const pendingBytes = isFreeing ? 0 : selectedPendingBytes(plan, selected)
  const localBytes = isFreeing ? selectedLocalBytes(plan, selected) : 0
  const fits = fitsOnDrive(plan, pendingBytes)
  const isBusy = isStarting || isRemoving
  const chosen = plan.chapters.map((chapter) => chapter.dir).filter((dir) => selected.has(dir))
  const choose = (chapters: ReadonlySet<string>): void => {
    // Only "All" with nothing picked yet can hold both kinds; it then means those left to send.
    const sending = toSend.map((chapter) => chapter.dir).filter((dir) => chapters.has(dir))
    setSelected(sending.length > 0 ? new Set(sending) : chapters)
    setIsConfirming(false)
  }

  return (
    <>
      <DialogBody>
        {children}
        <div className="flex flex-wrap gap-3">
          <StatTile
            label="Chapters"
            value={`${String(selected.size)}/${String(isFreeing ? toFree.length : toSend.length)}`}
          />
          {isFreeing ? (
            <StatTile label="To free" value={formatBytes(localBytes)} />
          ) : (
            <StatTile label="To send" value={formatBytes(pendingBytes)} />
          )}
          {!isFreeing && plan.freeBytes !== undefined && (
            <StatTile label="Free" value={formatBytes(plan.freeBytes)} isDanger={!fits} />
          )}
        </div>
        <ChapterPicker
          chapters={plan.chapters.map((chapter) => ({
            dir: chapter.dir,
            isDisabled: isBusy || (selected.size > 0 && canRemove(chapter) !== isFreeing),
            detail: <ChapterDetail chapter={chapter} />,
          }))}
          selected={selected}
          onChange={choose}
        />
        {isConfirming && (
          <ConfirmBox
            question={`Remove ${chapterCount(selected.size)} from this machine? The copy on Drive stays.`}
            confirmLabel="Remove"
            onCancel={() => {
              setIsConfirming(false)
            }}
            onConfirm={() => {
              setIsConfirming(false)
              onRemove(chosen)
            }}
          />
        )}
      </DialogBody>
      <DialogFooter>
        <Button onClick={onDismiss}>Cancel</Button>
        {isFreeing ? (
          <Button
            variant={ButtonVariant.Primary}
            icon={Eraser}
            isLoading={isRemoving}
            disabled={selected.size === 0 || isBusy || isConfirming}
            onClick={() => {
              setIsConfirming(true)
            }}
          >
            {freeUpLabel(localBytes, isRemoving)}
          </Button>
        ) : (
          <Button
            variant={ButtonVariant.Primary}
            icon={HardDriveUpload}
            disabled={!fits || selected.size === 0 || isBusy}
            onClick={() => {
              onStart(chosen)
            }}
          >
            Send to Drive
          </Button>
        )}
      </DialogFooter>
    </>
  )
}

function freeUpLabel(bytes: number, isRemoving: boolean): string {
  if (isRemoving) return 'Removing…'
  return bytes === 0 ? 'Free up' : `Free up ${formatBytes(bytes)}`
}

interface ChapterDetailProps {
  readonly chapter: ArchiveChapter
}

function ChapterDetail({ chapter }: ChapterDetailProps): ReactElement {
  return (
    <>
      {canRemove(chapter) && (
        <HardDrive className="size-3.5 text-accent-soft" aria-label="On Drive" />
      )}
      {chapter.changed && <span className="text-accent-soft">Changed</span>}
      {formatBytes(chapter.changed ? chapter.pendingBytes : chapter.sizeBytes)}
    </>
  )
}
