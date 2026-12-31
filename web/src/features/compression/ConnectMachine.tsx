import { useMutation } from '@tanstack/react-query'
import { ChevronLeft, Copy } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { setAcceptsRequests, useCompressionMachines } from '../../api/compression-queries'
import { DialogBody, DialogHeader } from '../../app/Dialog'
import { Button, ButtonVariant } from '../../ui/Button'
import { IconButton } from '../../ui/IconButton'
import { Switch } from '../../ui/Switch'
import { TEXT_FIELD } from '../../ui/text-field'
import { ConnectionRequests } from './ConnectionRequests'
import { ErrorText } from './ErrorText'
import { MachineSystem, connectCommand, plainOrigin, reachableOrigin } from './connect-command'
import { useRefreshMachines } from './use-refresh-machines'

const ADDRESS_PLACEHOLDER = 'http://<server IP>:8765'
const NEW_MACHINE_PATH = '/new'

const SYSTEM_LABELS: Readonly<Record<MachineSystem, string>> = {
  [MachineSystem.Windows]: 'Windows',
  [MachineSystem.Unix]: 'macOS / Linux',
}

interface ConnectMachineProps {
  readonly onBack: () => void
  readonly onClose: () => void
}

export function ConnectMachine({ onBack, onClose }: ConnectMachineProps): ReactElement {
  const [address, setAddress] = useState(() => reachableOrigin(window.location))
  const [isAddressKnown] = useState(address !== '')
  const machines = useCompressionMachines()
  const origin = plainOrigin(address)
  return (
    <>
      <DialogHeader
        title="Connect a machine"
        detail="Same command every time"
        start={<IconButton icon={ChevronLeft} label="All machines" onClick={onBack} />}
        onClose={onClose}
      />
      <DialogBody>
        {machines.data !== undefined && <ConnectionRequests listed={machines.data} />}
        {!isAddressKnown && (
          <input
            className={`${TEXT_FIELD} font-mono`}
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
        )}
        {origin !== undefined && (
          <>
            {Object.values(MachineSystem).map((system) => (
              <CommandBox
                key={system}
                label={SYSTEM_LABELS[system]}
                command={connectCommand(origin, system)}
              />
            ))}
            <p className="text-[13px] text-muted">
              Or open{' '}
              <span className="font-semibold text-ink select-all">
                {origin}
                {NEW_MACHINE_PATH}
              </span>{' '}
              on that machine
            </p>
          </>
        )}
        {machines.isError && <ErrorText message={machines.error.message} />}
      </DialogBody>
      {machines.data !== undefined && (
        <div className="sticky bottom-0 border-t border-line bg-page px-6 py-3 text-sm">
          <RequestSwitch acceptsRequests={machines.data.acceptsRequests} />
        </div>
      )}
    </>
  )
}

interface CommandBoxProps {
  readonly label: string
  readonly command: string
}

function CommandBox({ label, command }: CommandBoxProps): ReactElement {
  const copy = useMutation({ mutationFn: () => navigator.clipboard.writeText(command) })
  return (
    <div className="grid gap-1.5" role="group" aria-label={label}>
      <p className="text-[13px] font-semibold text-muted">{label}</p>
      <div className="flex flex-wrap items-center justify-end gap-3 rounded-xl bg-page py-3 pr-3 pl-4">
        <code className="min-w-0 flex-1 basis-60 font-mono text-xs leading-relaxed wrap-anywhere select-all">
          {command}
        </code>
        {window.isSecureContext && (
          <Button
            variant={ButtonVariant.Primary}
            icon={Copy}
            onClick={() => {
              copy.mutate()
            }}
          >
            {copy.isSuccess ? 'Copied' : 'Copy'}
          </Button>
        )}
      </div>
    </div>
  )
}

interface RequestSwitchProps {
  readonly acceptsRequests: boolean
}

function RequestSwitch({ acceptsRequests }: RequestSwitchProps): ReactElement {
  const change = useMutation({ mutationFn: setAcceptsRequests, onSuccess: useRefreshMachines() })
  return (
    <div className="grid gap-1">
      <Switch
        label="New machines can ask"
        isOn={change.isPending ? change.variables : acceptsRequests}
        isDisabled={change.isPending}
        onChange={change.mutate}
      />
      {change.isError && <ErrorText message={change.error.message} />}
    </div>
  )
}
