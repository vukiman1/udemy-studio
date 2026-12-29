import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Pause } from 'lucide-react'
import type { ReactElement, ReactNode } from 'react'
import { cancelArchive, isArchiving, startArchive, useArchivePlan } from '../../api/archive-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { ArchivePlan, ArchiveRun } from '../../api/types'
import { Dialog, DialogBody, DialogFooter } from '../../app/Dialog'
import { RunInBackgroundButton } from '../../app/RunInBackgroundButton'
import { TransferProgress } from '../../app/TransferProgress'
import { TransferResult } from '../../app/TransferResult'
import { Button, ButtonVariant } from '../../ui/Button'
import { useHasWatchedRun } from '../publish/use-has-watched-run'
import { ArchivePlanForm } from './ArchivePlanForm'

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
    mutationFn: (chapters: readonly string[]) => startArchive(courseId, chapters),
    onSuccess: refresh,
  })
  const cancel = useMutation({ mutationFn: () => cancelArchive(courseId), onSuccess: refresh })
  const isActive = run !== undefined && isArchiving(run)
  const hasWatchedRun = useHasWatchedRun(isActive, start.isSuccess)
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
          isStarting={start.isPending}
          onStart={start.mutate}
          onDismiss={onClose}
        >
          <RunResult run={run} hasWatchedRun={hasWatchedRun} />
          {error !== null && <ErrorNote message={error.message} />}
        </ArchivePlanSection>
      )}
    </Dialog>
  )
}

interface RunResultProps {
  readonly run: ArchiveRun | undefined
  readonly hasWatchedRun: boolean
}

function RunResult({ run, hasWatchedRun }: RunResultProps): ReactElement | null {
  if (run === undefined || run.state === 'queued' || run.state === 'running') return null
  if (!hasWatchedRun && run.state !== 'failed') return null
  return <TransferResult run={run} state={run.state} />
}

interface ArchivePlanSectionProps {
  readonly courseId: string
  readonly isStarting: boolean
  readonly onStart: (chapters: readonly string[]) => void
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
      <ArchivePlanForm key={archivedState(plan.data)} plan={plan.data} {...actions}>
        {children}
      </ArchivePlanForm>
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

function archivedState(plan: ArchivePlan): string {
  return plan.chapters
    .map((chapter) => `${chapter.dir}:${String(chapter.archived)}:${String(chapter.changed)}`)
    .join('/')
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
