import { History } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { useLearningBackups, useLearningBackupStatus } from '../../api/learning-backup-queries'
import { Button, ButtonVariant } from '../../ui/Button'
import { backupTime } from './backup-labels'
import { RestoreBackupDialog } from './RestoreBackupDialog'

export function LearningBackupField(): ReactElement {
  const status = useLearningBackupStatus()
  const backups = useLearningBackups()
  const [isRestoring, setIsRestoring] = useState(false)
  const listed = backups.data ?? []
  const hasSuggestion = listed.some((backup) => backup.isSuggested)
  const failure = status.data?.failure ?? status.error?.message ?? backups.error?.message

  return (
    <div className="grid justify-items-start gap-3">
      {status.data !== undefined && (
        <span className="text-[15px] tabular-nums">
          {lastBackupLabel(status.data.lastBackupAt)}
        </span>
      )}
      {failure !== undefined && (
        <p className="text-[13px] text-danger" role="alert">
          {failure}
        </p>
      )}
      {hasSuggestion && <p className="text-[13px] text-accent-soft">Backup found</p>}
      <Button
        variant={hasSuggestion ? ButtonVariant.Primary : ButtonVariant.Secondary}
        icon={History}
        disabled={listed.length === 0}
        onClick={() => {
          setIsRestoring(true)
        }}
      >
        Restore
      </Button>
      {isRestoring && (
        <RestoreBackupDialog
          backups={listed}
          onClose={() => {
            setIsRestoring(false)
          }}
        />
      )}
    </div>
  )
}

function lastBackupLabel(lastBackupAt: string | undefined): string {
  return lastBackupAt === undefined ? 'Not backed up yet' : `Backed up ${backupTime(lastBackupAt)}`
}
