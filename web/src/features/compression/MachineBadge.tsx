import type { ReactElement } from 'react'
import type { CompressionMachine } from '../../api/types'
import { StatusBadge, StatusTone } from '../../ui/StatusBadge'

interface MachineBadgeProps {
  readonly machine: CompressionMachine
}

export function MachineBadge({ machine }: MachineBadgeProps): ReactElement {
  if (machine.request !== undefined)
    return <StatusBadge tone={StatusTone.Accent}>Wants to connect</StatusBadge>
  if (machine.isOnline) return <StatusBadge tone={StatusTone.Success}>Online</StatusBadge>
  return (
    <StatusBadge tone={StatusTone.Neutral}>
      {machine.lastSeenAt === undefined ? 'Not connected' : 'Offline'}
    </StatusBadge>
  )
}
