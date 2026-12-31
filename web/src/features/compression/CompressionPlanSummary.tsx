import { useState, type ReactElement, type ReactNode } from 'react'
import { Archive } from 'lucide-react'
import { useCompressionPlan } from '../../api/compression-queries'
import type { CompressionPlan } from '../../api/types'
import { DialogBody, DialogFooter } from '../../app/Dialog'
import { DialogSkeleton } from '../../app/DialogSkeleton'
import { Button, ButtonVariant } from '../../ui/Button'
import { ChapterPicker } from '../../ui/ChapterPicker'
import { StatTile } from '../../ui/StatTile'
import { formatRoughDuration } from '../../app/rough-duration'
import { formatBytes } from './format'
import { Machines } from './Machines'
import { estimatedSizeAfter, selectionTotals, type SizeEstimate } from './selection-totals'

const NOTHING_SELECTED = '—'

interface CompressionPlanSummaryProps {
  readonly courseId: string
  readonly isStarting: boolean
  readonly onStart: (chapters: readonly string[]) => void
  readonly onDismiss: () => void
  readonly onOpenMachine: (machineName: string) => void
  readonly onConnectMachine: () => void
  readonly children: ReactNode
}

export function CompressionPlanSummary({
  courseId,
  children,
  ...actions
}: CompressionPlanSummaryProps): ReactElement {
  const plan = useCompressionPlan(courseId)
  if (plan.data !== undefined && plan.data.chapters.length > 0)
    return (
      <CompressionPlanForm
        key={plan.data.chapters.map((chapter) => chapter.dir).join('|')}
        plan={plan.data}
        {...actions}
      >
        {children}
      </CompressionPlanForm>
    )

  return (
    <>
      <DialogBody>
        {children}
        {plan.isError && (
          <p className="text-danger" role="alert">
            Could not check the videos ({plan.error.message}).
          </p>
        )}
        {plan.isPending && <DialogSkeleton label="Checking videos…" tiles={4} hasChapters />}
        {plan.data !== undefined && (
          <>
            <p>Nothing left to compress.</p>
            <SkippedVideos {...plan.data} />
          </>
        )}
        <Machines onOpen={actions.onOpenMachine} onConnect={actions.onConnectMachine} />
      </DialogBody>
      <DialogFooter>
        <Button variant={ButtonVariant.Primary} onClick={actions.onDismiss}>
          Close
        </Button>
      </DialogFooter>
    </>
  )
}

interface CompressionPlanFormProps extends Omit<CompressionPlanSummaryProps, 'courseId'> {
  readonly plan: CompressionPlan
}

function CompressionPlanForm({
  plan,
  isStarting,
  onStart,
  onDismiss,
  onOpenMachine,
  onConnectMachine,
  children,
}: CompressionPlanFormProps): ReactElement {
  const [selected, setSelected] = useState<ReadonlySet<string>>(
    () => new Set(plan.chapters.map((chapter) => chapter.dir)),
  )
  const totals = selectionTotals(plan.chapters, selected)
  const after = estimatedSizeAfter(totals.totalBytes, plan.expectedShareAfter)

  return (
    <>
      <DialogBody>
        {children}
        <div className="flex flex-wrap gap-3">
          <StatTile label="Videos" value={String(totals.videos)} />
          <StatTile label="Current size" value={formatBytes(totals.totalBytes)} />
          <SizeAfterTile estimate={after} hasSelection={totals.videos > 0} />
          <StatTile
            label="Estimated time"
            value={
              totals.videos > 0
                ? `~ ${formatRoughDuration(totals.estimatedSeconds)}`
                : NOTHING_SELECTED
            }
          />
        </div>
        <ChapterPicker
          chapters={plan.chapters.map((chapter) => ({
            dir: chapter.dir,
            detail: `${videoCount(chapter.videos)} · ${formatBytes(chapter.totalBytes)}`,
          }))}
          selected={selected}
          onChange={setSelected}
        />
        <SkippedVideos {...plan} />
        <Machines onOpen={onOpenMachine} onConnect={onConnectMachine} />
      </DialogBody>
      <DialogFooter>
        <Button onClick={onDismiss}>Cancel</Button>
        <Button
          variant={ButtonVariant.Primary}
          icon={Archive}
          disabled={isStarting || selected.size === 0}
          onClick={() => {
            onStart([...selected])
          }}
        >
          Compress
        </Button>
      </DialogFooter>
    </>
  )
}

function videoCount(videos: number): string {
  return videos === 1 ? '1 video' : `${String(videos)} videos`
}

interface SizeAfterTileProps {
  readonly estimate: SizeEstimate
  readonly hasSelection: boolean
}

function SizeAfterTile({ estimate, hasSelection }: SizeAfterTileProps): ReactElement {
  const label = 'Size after (estimate)'
  if (!hasSelection) return <StatTile label={label} value={NOTHING_SELECTED} />
  const range = `${formatBytes(estimate.lowBytes)} – ${formatBytes(estimate.highBytes)}`
  if (estimate.likelyBytes === undefined) return <StatTile label={label} value={range} />
  return <StatTile label={label} value={`≈ ${formatBytes(estimate.likelyBytes)}`} note={range} />
}

interface SkippedVideosProps {
  readonly alreadyHevc: number
  readonly otherCodec: number
  readonly notWorthIt: number
  readonly staged: number
  readonly unreadable: number
}

function SkippedVideos({
  alreadyHevc,
  otherCodec,
  notWorthIt,
  staged,
  unreadable,
}: SkippedVideosProps): ReactElement | null {
  const leftAlone = [
    alreadyHevc > 0 ? `${String(alreadyHevc)} already H.265` : '',
    otherCodec > 0 ? `${String(otherCodec)} other codec` : '',
    notWorthIt > 0 ? `${String(notWorthIt)} not smaller last time` : '',
    staged > 0 ? `${String(staged)} waiting to merge` : '',
    unreadable > 0 ? `${String(unreadable)} unreadable (maybe still downloading)` : '',
  ].filter((part) => part !== '')
  if (leftAlone.length === 0) return null
  return <p className="text-xs text-muted">Skipped: {leftAlone.join(', ')}.</p>
}
