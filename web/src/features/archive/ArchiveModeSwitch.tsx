import type { ReactElement } from 'react'
import { ArchiveMode } from './archive-selection'

interface ArchiveModeSwitchProps {
  readonly modes: readonly ArchiveMode[]
  readonly mode: ArchiveMode
  readonly onChange: (mode: ArchiveMode) => void
}

const MODE_LABELS: Readonly<Record<ArchiveMode, string>> = {
  [ArchiveMode.Send]: 'Send',
  [ArchiveMode.Download]: 'Download',
  [ArchiveMode.Remove]: 'Remove',
}

export function ArchiveModeSwitch({ modes, mode, onChange }: ArchiveModeSwitchProps): ReactElement {
  return (
    <div className="flex w-fit gap-1 rounded-full bg-page p-1" role="radiogroup" aria-label="Mode">
      {modes.map((value) => (
        <label
          key={value}
          className="cursor-pointer rounded-full px-4 py-1.5 text-[13px] font-semibold text-muted has-checked:bg-accent/15 has-checked:text-accent-soft has-focus-visible:outline-2 has-focus-visible:outline-accent"
        >
          <input
            type="radio"
            name="drive-mode"
            className="sr-only"
            checked={mode === value}
            onChange={() => {
              onChange(value)
            }}
          />
          {MODE_LABELS[value]}
        </label>
      ))}
    </div>
  )
}
