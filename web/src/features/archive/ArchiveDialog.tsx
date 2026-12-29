import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Pause } from 'lucide-react'
import { useState, type ReactElement, type ReactNode } from 'react'
import {
  cancelArchive,
  isArchiving,
  startTransfer,
  useArchivePlan,
} from '../../api/archive-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { ArchiveDirection, ArchivePlan, ArchiveRun } from '../../api/types'
import { Dialog, DialogBody, DialogFooter } from '../../app/Dialog'
import { RunInBackgroundButton } from '../../app/RunInBackgroundButton'
import { TransferProgress } from '../../app/TransferProgress'
import { TransferResult } from '../../app/TransferResult'
import { Button, ButtonVariant } from '../../ui/Button'
import { useHasWatchedRun } from '../publish/use-has-watched-run'
import { ArchivePlanForm } from './ArchivePlanForm'
import { initialDirection } from './archive-selection'
import { DirectionSwitch } from './DirectionSwitch'
import { DownloadPlanForm } from './DownloadPlanForm'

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
  const isActive = run !== undefined && isArchiving(run)
  const hasWatchedRun = useHasWatchedRun(isActive, start.isSuccess)
  const shownRun = run !== undefined && (hasWatchedRun || run.state === 'failed') ? run : undefined
  const error = start.error ?? cancel.error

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
          onStart={start.mutate}
          onDismiss={onClose}
        >
          <RunResult run={shownRun} />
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

interface ArchivePlanSectionProps {
  readonly courseId: string
  readonly lastDirection: ArchiveDirection | undefined
  readonly isStarting: boolean
  readonly onStart: (request: TransferRequest) => void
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
  onStart,
  children,
  ...form
}: TransferFormProps): ReactElement {
  const [direction, setDirection] = useState(() => initialDirection(plan, lastDirection))
  const Form = direction === 'upload' ? ArchivePlanForm : DownloadPlanForm
  return (
    <Form
      plan={plan}
      onStart={(chapters) => {
        onStart({ direction, chapters })
      }}
      {...form}
    >
      {children}
      {plan.downloads.length > 0 && (
        <DirectionSwitch direction={direction} onChange={setDirection} />
      )}
    </Form>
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
