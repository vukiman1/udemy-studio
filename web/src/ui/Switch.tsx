import type { ReactElement } from 'react'

interface SwitchProps {
  readonly label: string
  readonly isOn: boolean
  readonly isDisabled: boolean
  readonly onChange: (isOn: boolean) => void
}

export function Switch({ label, isOn, isDisabled, onChange }: SwitchProps): ReactElement {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-4 py-1 font-semibold">
      {label}
      <input
        type="checkbox"
        role="switch"
        className="peer sr-only"
        checked={isOn}
        disabled={isDisabled}
        onChange={(event) => {
          onChange(event.target.checked)
        }}
      />
      <span
        className={`flex h-7 w-12 shrink-0 items-center rounded-full p-[3px] transition-colors peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-accent ${isOn ? 'justify-end bg-accent' : 'justify-start bg-track'}`}
        aria-hidden="true"
      >
        <span className="size-[22px] rounded-full bg-white shadow-sm" />
      </span>
    </label>
  )
}
