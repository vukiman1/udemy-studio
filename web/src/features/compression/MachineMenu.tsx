import { Trash2 } from 'lucide-react'
import type { ReactElement } from 'react'
import { MoreMenu } from '../../ui/MoreMenu'

interface MachineMenuProps {
  readonly onRemove: () => void
}

export function MachineMenu({ onRemove }: MachineMenuProps): ReactElement {
  return (
    <MoreMenu items={[{ label: 'Remove', icon: Trash2, isDanger: true, onChoose: onRemove }]} />
  )
}
