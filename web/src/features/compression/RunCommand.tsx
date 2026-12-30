import { useMutation } from '@tanstack/react-query'
import { Copy } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { TEXT_FIELD } from '../../ui/text-field'
import { WorkerSystem, reachableOrigin, workerCommand } from './worker-command'

const ADDRESS_PLACEHOLDER = 'http://<server IP>:8765'

const SYSTEM_LABELS: Readonly<Record<WorkerSystem, string>> = {
  [WorkerSystem.Unix]: 'macOS / Linux',
  [WorkerSystem.Windows]: 'Windows',
}

interface RunCommandProps {
  readonly token: string
}

export function RunCommand({ token }: RunCommandProps): ReactElement {
  const [address, setAddress] = useState(() => reachableOrigin(window.location))
  const [system, setSystem] = useState(() =>
    navigator.userAgent.includes('Windows') ? WorkerSystem.Windows : WorkerSystem.Unix,
  )
  const command = workerCommand(address, token, system)
  const copy = useMutation({ mutationFn: (text: string) => navigator.clipboard.writeText(text) })

  return (
    <div className="grid gap-2">
      {command !== undefined && (
        <>
          <div className="flex gap-2" role="group" aria-label="System">
            {Object.values(WorkerSystem).map((value) => (
              <Button
                key={value}
                size={ButtonSize.Small}
                variant={value === system ? ButtonVariant.Primary : ButtonVariant.Secondary}
                aria-pressed={value === system}
                onClick={() => {
                  copy.reset()
                  setSystem(value)
                }}
              >
                {SYSTEM_LABELS[value]}
              </Button>
            ))}
          </div>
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
