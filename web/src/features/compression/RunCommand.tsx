import { useMutation } from '@tanstack/react-query'
import { Copy } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { Button, ButtonSize } from '../../ui/Button'
import { LabeledField } from '../../ui/LabeledField'
import { TEXT_FIELD } from '../../ui/text-field'
import { reachableOrigin, workerCommand } from './worker-command'

const ADDRESS_PLACEHOLDER = 'http://<server IP>:8765'

interface RunCommandProps {
  readonly token: string
}

export function RunCommand({ token }: RunCommandProps): ReactElement {
  const [address, setAddress] = useState(() => reachableOrigin(window.location))
  const command = workerCommand(address, token)
  const copy = useMutation({ mutationFn: (text: string) => navigator.clipboard.writeText(text) })

  return (
    <div className="grid gap-2">
      <LabeledField label="Server address">
        <input
          className={`${TEXT_FIELD} font-mono`}
          type="url"
          autoComplete="off"
          spellCheck={false}
          placeholder={ADDRESS_PLACEHOLDER}
          value={address}
          onChange={(event) => {
            setAddress(event.target.value)
          }}
        />
      </LabeledField>
      {command !== undefined && (
        <>
          <p className="text-xs text-muted">
            Run this in a terminal on this machine only, and add another machine for the next
            computer. The token is shown only once.
          </p>
          <code className="rounded-lg bg-surface-raised p-3 font-mono text-[11px] wrap-anywhere select-all">
            {command}
          </code>
          {/* Browsers offer the clipboard only over https or on localhost. */}
          {window.isSecureContext && (
            <Button
              className="justify-self-start"
              size={ButtonSize.Small}
              icon={Copy}
              onClick={() => {
                copy.mutate(command)
              }}
            >
              {copy.isSuccess ? 'Copied' : 'Copy'}
            </Button>
          )}
        </>
      )}
    </div>
  )
}
