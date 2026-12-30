import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactElement } from 'react'
import { cancelCompression, isCompressing, startCompression } from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionRun } from '../../api/types'
import { Dialog, DialogBody, DialogFooter, DialogHeader } from '../../app/Dialog'
import { RunInBackgroundButton } from '../../app/RunInBackgroundButton'
import { Button, ButtonVariant } from '../../ui/Button'
import { CompressionPlanSummary } from './CompressionPlanSummary'
import { CompressionProgress } from './CompressionProgress'
import { CompressionResult } from './CompressionResult'
import { MachineDetail } from './MachineDetail'
import { Machines, type OpenMachine } from './Machines'

interface CompressionDialogProps {
  readonly courseId: string
  readonly title: string
  readonly run: CompressionRun | undefined
  readonly onClose: () => void
}

export function CompressionDialog({
  courseId,
  title,
  run,
  onClose,
}: CompressionDialogProps): ReactElement {
  const queryClient = useQueryClient()
  const [openMachine, setOpenMachine] = useState<OpenMachine>()
  const refresh = (): Promise<void> =>
    queryClient.invalidateQueries({ queryKey: QUERY_KEYS.courseTools })
  const start = useMutation({
    mutationFn: (chapters: readonly string[]) => startCompression(courseId, chapters),
    onSuccess: () => {
      cancel.reset()
      return refresh()
    },
  })
  const cancel = useMutation({ mutationFn: () => cancelCompression(courseId), onSuccess: refresh })
  const isRunning = run !== undefined && isCompressing(run)
  const isStopping = cancel.isPending || cancel.isSuccess
  const error = start.error ?? cancel.error
  const errorNote = error !== null && (
    <p className="text-[13px] text-danger" role="alert">
      {error.message}
    </p>
  )

  return (
    <Dialog label={`Compress videos: ${title}`} onClose={onClose}>
      {openMachine !== undefined && (
        <MachineDetail
          key={openMachine.name}
          open={openMachine}
          onBack={() => {
            setOpenMachine(undefined)
          }}
          onClose={onClose}
        />
      )}
      {/* Kept while a machine is open, so the chapters chosen are still there afterwards. */}
      <div hidden={openMachine !== undefined}>
        <DialogHeader
          title={isRunning ? 'Compressing videos' : 'Compress videos'}
          detail={title}
          onClose={onClose}
        />
        {isRunning ? (
          <>
            <DialogBody>
              <CompressionProgress run={run} />
              <Machines run={run} onOpen={setOpenMachine} />
              {errorNote}
            </DialogBody>
            <DialogFooter>
              <Button
                variant={ButtonVariant.Ghost}
                isLoading={isStopping}
                disabled={isStopping}
                onClick={() => {
                  cancel.mutate()
                }}
              >
                {isStopping ? 'Stopping…' : 'Stop'}
              </Button>
              <RunInBackgroundButton onClick={onClose} />
            </DialogFooter>
          </>
        ) : (
          <CompressionPlanSummary
            courseId={courseId}
            onOpenMachine={setOpenMachine}
            isStarting={start.isPending}
            onStart={(chapters) => {
              start.mutate(chapters)
            }}
            onDismiss={onClose}
          >
            {run !== undefined && <CompressionResult run={run} />}
            {errorNote}
          </CompressionPlanSummary>
        )}
      </div>
    </Dialog>
  )
}
