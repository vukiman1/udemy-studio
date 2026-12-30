import type { ReactElement } from 'react'

interface ErrorTextProps {
  readonly message: string
}

export function ErrorText({ message }: ErrorTextProps): ReactElement {
  return (
    <p className="text-[13px] text-danger" role="alert">
      {message}
    </p>
  )
}
