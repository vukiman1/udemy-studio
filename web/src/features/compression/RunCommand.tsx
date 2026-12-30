import { useMutation } from '@tanstack/react-query'
import { Copy } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { Button, ButtonVariant } from '../../ui/Button'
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
      {command !== undefined && (
        <>
          <div className="flex flex-wrap items-center justify-end gap-3 rounded-xl bg-page py-3 pr-3 pl-4">
            <code className="min-w-0 flex-1 basis-60 font-mono text-xs leading-relaxed wrap-anywhere select-all">
              {command}
            </code>
            {/* Browsers offer the clipboard only over https or on localhost. */}
            {window.isSecureContext && (
              <Button
                variant={ButtonVariant.Primary}
                icon={Copy}
                onClick={() => {
                  copy.mutate(command)
                }}
              >
                {copy.isSuccess ? 'Copied' : 'Copy'}
              </Button>
            )}
          </div>
          <p className="text-xs text-muted">Shown only once</p>
        </>
      )}
      <details className="text-xs text-muted" open={command === undefined ? true : undefined}>
        <summary className="cursor-pointer py-1">Server address</summary>
        <input
          className={`${TEXT_FIELD} mt-1 w-full font-mono`}
          type="url"
          aria-label="Server address"
          autoComplete="off"
          spellCheck={false}
          placeholder={ADDRESS_PLACEHOLDER}
          value={address}
          onChange={(event) => {
            setAddress(event.target.value)
          }}
        />
      </details>
    </div>
  )
}
