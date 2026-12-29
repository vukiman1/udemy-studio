import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Copy, KeyRound } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { createWorkerToken, useCompressionWorkers } from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionWorkerStatus, CompressionWorkerVideo } from '../../api/types'
import { Button, ButtonSize } from '../../ui/Button'
import { LabeledField } from '../../ui/LabeledField'
import { StatusBadge, StatusTone } from '../../ui/StatusBadge'
import { TEXT_FIELD } from '../../ui/text-field'
import { reachableOrigin, workerCommand } from './worker-command'

const PERCENT = 100
const ADDRESS_PLACEHOLDER = 'http://<server IP>:8765'

export function HelpingMachines(): ReactElement | null {
  const machines = useCompressionWorkers()
  const queryClient = useQueryClient()
  const token = useMutation({
    mutationFn: createWorkerToken,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionWorkers }),
  })
  if (machines.data === undefined)
    return machines.isError ? <ErrorText message={machines.error.message} /> : null
  const { isEnabled, workers } = machines.data

  return (
    <section className="grid gap-3 text-[13px]" aria-label="Helping machines">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-[15px] font-semibold">Helping machines</h3>
        <Button
          size={ButtonSize.Small}
          icon={KeyRound}
          isLoading={token.isPending}
          disabled={token.isPending}
          onClick={() => {
            token.mutate()
          }}
        >
          {isEnabled ? 'New token' : 'Add a machine'}
        </Button>
      </div>
      {isEnabled && token.data === undefined && (
        <p className="text-xs text-muted">A new token stops the old one from working.</p>
      )}
      {token.isError && <ErrorText message={token.error.message} />}
      {token.data !== undefined && <RunCommand token={token.data} />}
      {workers.length > 0 && (
        <ul className="grid gap-2">
          {workers.map((worker) => (
            <WorkerRow key={worker.name} worker={worker} />
          ))}
        </ul>
      )}
    </section>
  )
}

interface RunCommandProps {
  readonly token: string
}

function RunCommand({ token }: RunCommandProps): ReactElement {
  const [address, setAddress] = useState(() => reachableOrigin(window.location))
  const command = workerCommand(address, token)
  const copy = useMutation({ mutationFn: (text: string) => navigator.clipboard.writeText(text) })

  return (
    <div className="grid gap-2">
      <LabeledField label="Server address on Tailscale or the LAN">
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
            Run this in a terminal on the other machine. The token is shown only once.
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

interface WorkerRowProps {
  readonly worker: CompressionWorkerStatus
}

function WorkerRow({ worker }: WorkerRowProps): ReactElement {
  const active = worker.videos.find((video) => video.state !== 'waiting') ?? worker.videos[0]
  return (
    <li className="grid gap-1">
      <span className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{worker.name}</span>
        <StatusBadge tone={worker.isOnline ? StatusTone.Success : StatusTone.Neutral}>
          {worker.isOnline ? 'Online' : 'Offline'}
        </StatusBadge>
        <span className="text-xs text-muted tabular-nums">{worker.finished} done</span>
      </span>
      {active !== undefined && (
        <span className="wrap-anywhere text-muted">
          {active.chapter} · {active.lectureTitle} ({videoStatus(active)})
        </span>
      )}
    </li>
  )
}

function videoStatus({ state, encodedSeconds, lengthSeconds }: CompressionWorkerVideo): string {
  if (state !== 'encoding' || lengthSeconds === 0) return state
  return `${String(Math.min(PERCENT, Math.round((encodedSeconds / lengthSeconds) * PERCENT)))}%`
}

interface ErrorTextProps {
  readonly message: string
}

function ErrorText({ message }: ErrorTextProps): ReactElement {
  return (
    <p className="text-[13px] text-danger" role="alert">
      {message}
    </p>
  )
}
