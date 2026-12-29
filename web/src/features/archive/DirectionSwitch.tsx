import type { ReactElement } from 'react'
import type { ArchiveDirection } from '../../api/types'

interface DirectionSwitchProps {
  readonly direction: ArchiveDirection
  readonly onChange: (direction: ArchiveDirection) => void
}

const DIRECTIONS: readonly { readonly value: ArchiveDirection; readonly label: string }[] = [
  { value: 'upload', label: 'Send' },
  { value: 'download', label: 'Download' },
]

export function DirectionSwitch({ direction, onChange }: DirectionSwitchProps): ReactElement {
  return (
    <div
      className="flex w-fit gap-1 rounded-full bg-page p-1"
      role="radiogroup"
      aria-label="Direction"
    >
      {DIRECTIONS.map(({ value, label }) => (
        <label
          key={value}
          className="cursor-pointer rounded-full px-4 py-1.5 text-[13px] font-semibold text-muted has-checked:bg-accent/15 has-checked:text-accent-soft has-focus-visible:outline-2 has-focus-visible:outline-accent"
        >
          <input
            type="radio"
            name="drive-direction"
            className="sr-only"
            checked={direction === value}
            onChange={() => {
              onChange(value)
            }}
          />
          {label}
        </label>
      ))}
    </div>
  )
}
