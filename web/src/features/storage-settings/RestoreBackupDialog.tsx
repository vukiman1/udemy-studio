import { useMutation, useQueryClient } from '@tanstack/react-query'
import { History } from 'lucide-react'
import { useId, useState, type ReactElement } from 'react'
import { restoreLearningBackup } from '../../api/learning-backup-queries'
import type { LearningBackup, RestoredLearning } from '../../api/types'
import { Dialog, DialogBody, DialogFooter } from '../../app/Dialog'
import { Button, ButtonVariant } from '../../ui/Button'
import { backupTime, learningCounts } from './backup-labels'

const DIALOG_TITLE = 'Restore progress & notes'

interface RestoreBackupDialogProps {
  readonly backups: readonly LearningBackup[]
  readonly onClose: () => void
}

export function RestoreBackupDialog({ backups, onClose }: RestoreBackupDialogProps): ReactElement {
  const queryClient = useQueryClient()
  const groupName = useId()
  const [chosenId, setChosenId] = useState(
    () => (backups.find((backup) => backup.isSuggested) ?? backups[0])?.id,
  )
  const restore = useMutation({
    mutationFn: restoreLearningBackup,
    onSuccess: () => {
      void queryClient.invalidateQueries()
    },
  })

  return (
    <Dialog label={DIALOG_TITLE} onClose={onClose}>
      <DialogBody>
        <h2 className="text-lg font-semibold">{DIALOG_TITLE}</h2>
        <div className="grid gap-1" role="radiogroup" aria-label="Backups">
          {backups.map((backup) => (
            <label
              key={backup.id}
              className="flex items-center gap-3 rounded-lg px-2 py-2 hover:bg-ink/7"
            >
              <input
                type="radio"
                name={groupName}
                className="size-4 shrink-0 accent-accent"
                checked={backup.id === chosenId}
                disabled={restore.isPending}
                onChange={() => {
                  restore.reset()
                  setChosenId(backup.id)
                }}
              />
              <span className="tabular-nums">{backupLabel(backup)}</span>
            </label>
          ))}
        </div>
        {restore.isError && (
          <p className="text-[13px] text-danger" role="alert">
            {restore.error.message}
          </p>
        )}
        {restore.data !== undefined && <p role="status">{restoredLabel(restore.data)}</p>}
      </DialogBody>
      <DialogFooter>
        <Button variant={ButtonVariant.Ghost} onClick={onClose}>
          {restore.isSuccess ? 'Close' : 'Cancel'}
        </Button>
        <Button
          variant={ButtonVariant.Primary}
          icon={History}
          isLoading={restore.isPending}
          disabled={restore.isPending || restore.isSuccess || chosenId === undefined}
          onClick={() => {
            if (chosenId !== undefined) restore.mutate(chosenId)
          }}
        >
          Restore
        </Button>
      </DialogFooter>
    </Dialog>
  )
}

function backupLabel(backup: LearningBackup): string {
  const label = `${backupTime(backup.modifiedAt)} · ${learningCounts(backup.lectures, backup.notes)}`
  return backup.isThisInstallation ? `${label} · This app` : label
}

function restoredLabel({ lectures, notes }: RestoredLearning): string {
  if (lectures + notes === 0) return 'Already up to date'
  return `Restored · ${learningCounts(lectures, notes)}`
}
