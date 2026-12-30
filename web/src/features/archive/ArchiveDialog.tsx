import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CircleCheck, Pause } from 'lucide-react'
import { useState, type ReactElement, type ReactNode } from 'react'
import {
  cancelArchive,
  isArchiving,
  removeFromThisMachine,
  startTransfer,
  useArchivePlan,
} from '../../api/archive-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { ArchiveDirection, ArchivePlan, ArchiveRemoval, ArchiveRun } from '../../api/types'
import { Dialog, DialogBody, DialogFooter } from '../../app/Dialog'
import { useDialogView } from '../../app/open-dialog'
import { RunInBackgroundButton } from '../../app/RunInBackgroundButton'
import { TransferProgress } from '../../app/TransferProgress'
import { TransferResult } from '../../app/TransferResult'
import { Button, ButtonVariant } from '../../ui/Button'
import { formatBytes } from '../compression/format'
import { useHasWatchedRun } from '../publish/use-has-watched-run'
import { ArchiveModeSwitch } from './ArchiveModeSwitch'
import { ArchivePlanForm } from './ArchivePlanForm'
import { ArchiveMode, availableModes, chapterCount, initialMode } from './archive-selection'
import { DownloadPlanForm } from './DownloadPlanForm'
import { RemoveChaptersForm } from './RemoveChaptersForm'

interface TransferRequest {
  readonly direction: ArchiveDirection
  readonly chapters: readonly string[]
}

interface ArchiveDialogProps {
  readonly courseId: string
  readonly title: string
  readonly run: ArchiveRun | undefined
  readonly onClose: () => void
}

export function ArchiveDialog({ courseId, title, run, onClose }: ArchiveDialogProps): ReactElement {
  const queryClient = useQueryClient()
  const refresh = (): Promise<void> =>
    queryClient.invalidateQueries({ queryKey: QUERY_KEYS.archiveRuns })
  const start = useMutation({
    mutationFn: ({ direction, chapters }: TransferRequest) =>
      startTransfer(courseId, direction, chapters),
    onSuccess: refresh,
  })
  const cancel = useMutation({ mutationFn: () => cancelArchive(courseId), onSuccess: refresh })
  const remove = useMutation({
    mutationFn: (chapters: readonly string[]) => removeFromThisMachine(courseId, chapters),
    onSettled: () =>
      Promise.all(
        [
          QUERY_KEYS.courses,
          QUERY_KEYS.course(courseId),
          QUERY_KEYS.courseTools,
          QUERY_KEYS.archivedCourses,
          QUERY_KEYS.archivePlan(courseId),
        ].map((queryKey) => queryClient.invalidateQueries({ queryKey })),
      ),
  })
  const isActive = run !== undefined && isArchiving(run)
  const hasWatchedRun = useHasWatchedRun(isActive, start.isSuccess)
  const shownRun = run !== undefined && (hasWatchedRun || run.state === 'failed') ? run : undefined
  const error = start.error ?? cancel.error ?? remove.error

  return (
    <Dialog label={`Drive: ${title}`} onClose={onClose}>
      {isActive ? (
        <>
          <DialogBody>
            {run.state === 'queued' ? (
              <p className="text-[15px] font-semibold">Queued</p>
            ) : (
              <TransferProgress run={run} />
            )}
            {error !== null && <ErrorNote message={error.message} />}
          </DialogBody>
          <DialogFooter>
            <Button
              variant={ButtonVariant.Ghost}
              icon={Pause}
              disabled={cancel.isPending}
              onClick={() => {
                cancel.mutate()
              }}
            >
              Stop
            </Button>
            <RunInBackgroundButton onClick={onClose} />
          </DialogFooter>
        </>
      ) : (
        <ArchivePlanSection
          courseId={courseId}
          lastDirection={shownRun?.direction}
          isStarting={start.isPending}
          isRemoving={remove.isPending}
          onStart={(request) => {
            remove.reset()
            start.mutate(request)
          }}
          onRemove={(chapters) => {
            start.reset()
            remove.mutate(chapters)
          }}
          onDismiss={onClose}
        >
          {remove.data === undefined ? (
            <RunResult run={shownRun} />
          ) : (
            <RemovalResult removal={remove.data} />
          )}
          {error !== null && <ErrorNote message={error.message} />}
        </ArchivePlanSection>
      )}
    </Dialog>
  )
}

interface RunResultProps {
  readonly run: ArchiveRun | undefined
}

function RunResult({ run }: RunResultProps): ReactElement | null {
  if (run === undefined || run.state === 'queued' || run.state === 'running') return null
  return <TransferResult run={run} state={run.state} />
}

interface RemovalResultProps {
  readonly removal: ArchiveRemoval
}

function RemovalResult({ removal }: RemovalResultProps): ReactElement {
  return (
    <p
      className="flex items-center gap-3 rounded-xl bg-success-soft px-4 py-3.5 text-[13px] font-semibold text-success"
      role="status"
    >
      <CircleCheck className="size-[18px] shrink-0" aria-hidden="true" />
      {`Removed ${chapterCount(removal.chapters)} · ${formatBytes(removal.freedBytes)}`}
    </p>
  )
}

interface ArchivePlanSectionProps {
  readonly courseId: string
  readonly lastDirection: ArchiveDirection | undefined
  readonly isStarting: boolean
  readonly isRemoving: boolean
  readonly onStart: (request: TransferRequest) => void
  readonly onRemove: (chapters: readonly string[]) => void
  readonly onDismiss: () => void
  readonly children: ReactNode
}

function ArchivePlanSection({
  courseId,
  children,
  ...actions
}: ArchivePlanSectionProps): ReactElement {
  const plan = useArchivePlan(courseId)
  if (plan.data !== undefined)
    return (
      <TransferForm key={archivedState(plan.data)} plan={plan.data} {...actions}>
        {children}
      </TransferForm>
    )
  return (
    <>
      <DialogBody>
        {children}
        {plan.isError ? (
          <ErrorNote message={plan.error.message} />
        ) : (
          <p className="text-muted">Loading…</p>
        )}
      </DialogBody>
      <DialogFooter>
        <Button onClick={actions.onDismiss}>Cancel</Button>
      </DialogFooter>
    </>
  )
}

interface TransferFormProps extends Omit<ArchivePlanSectionProps, 'courseId'> {
  readonly plan: ArchivePlan
}

function TransferForm({
  plan,
  lastDirection,
  isStarting,
  isRemoving,
  onStart,
  onRemove,
  onDismiss,
  children,
}: TransferFormProps): ReactElement {
  const [firstMode] = useState(() => initialMode(plan, lastDirection))
  const [view, setView] = useDialogView()
  const modes = availableModes(plan)
  const mode = modes.find((available) => available === view) ?? firstMode
  const header = (
    <>
      {children}
      {modes.length > 1 && <ArchiveModeSwitch modes={modes} mode={mode} onChange={setView} />}
    </>
  )
  const remove = (chapters: readonly string[]): void => {
    setView(undefined)
    onRemove(chapters)
  }
  const start = (direction: ArchiveDirection, chapters: readonly string[]): void => {
    setView(undefined)
    onStart({ direction, chapters })
  }
  if (mode === ArchiveMode.Remove)
    return (
      <RemoveChaptersForm
        plan={plan}
        isRemoving={isRemoving}
        onRemove={remove}
        onDismiss={onDismiss}
      >
        {header}
      </RemoveChaptersForm>
    )
  if (mode === ArchiveMode.Download)
    return (
      <DownloadPlanForm
        plan={plan}
        isStarting={isStarting || isRemoving}
        onStart={(chapters) => {
          start('download', chapters)
        }}
        onDismiss={onDismiss}
      >
        {header}
      </DownloadPlanForm>
    )
  return (
    <ArchivePlanForm
      plan={plan}
      isStarting={isStarting}
      isRemoving={isRemoving}
      onStart={(chapters) => {
        start('upload', chapters)
      }}
      onRemove={remove}
      onDismiss={onDismiss}
    >
      {header}
    </ArchivePlanForm>
  )
}

function archivedState({ chapters, downloads }: ArchivePlan): string {
  const here = chapters.map(
    (chapter) => `${chapter.dir}:${String(chapter.archived)}:${String(chapter.changed)}`,
  )
  const away = downloads.map((chapter) => `${chapter.dir}:${String(chapter.missingFiles)}`)
  return [...here, 'away', ...away].join('/')
}

interface ErrorNoteProps {
  readonly message: string
}

function ErrorNote({ message }: ErrorNoteProps): ReactElement {
  return (
    <p className="text-[13px] text-danger" role="alert">
      {message}
    </p>
  )
}
