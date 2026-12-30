import { KeyRound, Trash2 } from 'lucide-react'
import type { ReactElement } from 'react'
import { MoreMenu } from '../../ui/MoreMenu'

interface MachineMenuProps {
  readonly onNewCommand: () => void
  readonly onRemove: () => void
}

export function MachineMenu({ onNewCommand, onRemove }: MachineMenuProps): ReactElement {
  return (
    <MoreMenu
      items={[
        { label: 'New command', icon: KeyRound, onChoose: onNewCommand },
        { label: 'Remove', icon: Trash2, isDanger: true, onChoose: onRemove },
      ]}
    />
  )
}
