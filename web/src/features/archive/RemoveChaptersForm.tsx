import { Trash2 } from 'lucide-react'
import { useState, type MouseEvent, type ReactElement, type ReactNode } from 'react'
import type { ArchiveChapter, ArchivePlan } from '../../api/types'
import { DialogBody, DialogFooter } from '../../app/Dialog'
import { Button, ButtonVariant } from '../../ui/Button'
import { ChapterPicker } from '../../ui/ChapterPicker'
import { StatTile } from '../../ui/StatTile'
import { formatBytes } from '../compression/format'
import { canRemove, chapterCount, selectedLocalBytes } from './archive-selection'

interface RemoveChaptersFormProps {
  readonly plan: ArchivePlan
  readonly isRemoving: boolean
  readonly onRemove: (chapters: readonly string[]) => void
  readonly onDismiss: () => void
  readonly children: ReactNode
}

export function RemoveChaptersForm({
  plan,
  isRemoving,
  onRemove,
  onDismiss,
  children,
}: RemoveChaptersFormProps): ReactElement {
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const [isConfirming, setIsConfirming] = useState(false)

  return (
    <>
      <DialogBody>
        {children}
        <div className="flex flex-wrap gap-3">
          <StatTile
            label="Chapters"
            value={`${String(selected.size)}/${String(plan.chapters.length)}`}
          />
          <StatTile label="To free" value={formatBytes(selectedLocalBytes(plan, selected))} />
        </div>
        <ChapterPicker
          chapters={plan.chapters.map((chapter) => ({
            dir: chapter.dir,
            isDisabled: isRemoving || !canRemove(chapter),
            detail: <RemovalDetail chapter={chapter} />,
          }))}
          selected={selected}
          onChange={(chosen) => {
            setSelected(chosen)
            setIsConfirming(false)
          }}
        />
      </DialogBody>
      <DialogFooter>
        <Button onClick={onDismiss}>Cancel</Button>
        <Button
          variant={ButtonVariant.Danger}
          icon={Trash2}
          isLoading={isRemoving}
          disabled={selected.size === 0 || isRemoving}
          onClick={(event: MouseEvent<HTMLButtonElement>) => {
            const isDoubleClick = event.detail > 1
            if (isDoubleClick) return
            setIsConfirming(!isConfirming)
            if (isConfirming) onRemove([...selected])
          }}
        >
          {removeLabel(selected.size, isConfirming, isRemoving)}
        </Button>
      </DialogFooter>
    </>
  )
}

function removeLabel(selectedCount: number, isConfirming: boolean, isRemoving: boolean): string {
  if (isRemoving) return 'Removing…'
  return isConfirming ? `Remove ${chapterCount(selectedCount)}?` : 'Remove from this machine'
}

interface RemovalDetailProps {
  readonly chapter: ArchiveChapter
}

function RemovalDetail({ chapter }: RemovalDetailProps): ReactElement {
  return (
    <>
      {!chapter.archived && <span>Not on Drive</span>}
      {chapter.changed && <span className="text-accent-soft">Changed</span>}
      {formatBytes(chapter.sizeBytes)}
    </>
  )
}
