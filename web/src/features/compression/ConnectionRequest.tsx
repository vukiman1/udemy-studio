import { useMutation } from '@tanstack/react-query'
import { Check, Laptop } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { answerConnectionRequest } from '../../api/compression-queries'
import type {
  CompressionConnectionRequest,
  CompressionMachine,
  CompressionRequestAnswer,
} from '../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { TEXT_FIELD } from '../../ui/text-field'
import { ErrorText } from './ErrorText'
import { describeHost, describeUse } from './describe-host'
import { useRefreshMachines } from './use-refresh-machines'

const MAX_NAME_LENGTH = 64

interface ConnectionRequestProps {
  readonly request: CompressionConnectionRequest
  readonly machines: readonly CompressionMachine[]
}

export function ConnectionRequest({ request, machines }: ConnectionRequestProps): ReactElement {
  const { host, use, knownAs } = request
  const [name, setName] = useState(knownAs ?? host.name)
  const answer = useMutation({
    mutationFn: (given: CompressionRequestAnswer) => answerConnectionRequest(request.id, given),
    onSettled: useRefreshMachines(),
  })
  const wanted = name.trim().toLowerCase()
  const sameMachine = machines.find((machine) => machine.name.toLowerCase() === wanted)
  const isOnline = sameMachine?.isOnline === true
  const isUsedBefore =
    sameMachine !== undefined && (sameMachine.host === undefined || sameMachine.name === knownAs)
  const busyness = describeUse(use, host)
  return (
    <form
      className="grid gap-3.5 rounded-2xl bg-surface-raised p-4 text-sm ring-[1.5px] ring-accent ring-inset"
      aria-label={`${host.name} wants to connect`}
      onSubmit={(event) => {
        event.preventDefault()
        answer.mutate({ isApproved: true, name })
      }}
    >
      <div className="flex items-center gap-3">
        <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-accent/20 text-accent-soft">
          <Laptop className="size-5" aria-hidden="true" />
        </span>
        <div className="grid min-w-0 gap-0.5 wrap-anywhere">
          <p className="text-xs font-semibold text-accent-soft">Wants to connect</p>
          <p className="text-[15px] font-bold">{host.name}</p>
          <p className="text-[13px] text-muted">{describeHost(host)}</p>
          {busyness !== '' && <p className="text-[13px] text-muted tabular-nums">{busyness}</p>}
        </div>
      </div>
      <label className="grid gap-1.5 text-[13px] font-semibold text-muted">
        <span className="flex justify-between gap-3">
          Name
          {isUsedBefore && !isOnline && <span className="text-success">Used before</span>}
        </span>
        <input
          className={TEXT_FIELD}
          autoComplete="off"
          maxLength={MAX_NAME_LENGTH}
          value={name}
          onChange={(event) => {
            setName(event.target.value)
          }}
        />
      </label>
      {isOnline && (
        <p className="text-[13px] text-warning">Online now · approving stops the other run</p>
      )}
      {sameMachine !== undefined && !isUsedBefore && !isOnline && (
        <p className="text-[13px] text-warning">
          Name of another machine · approving takes its place
        </p>
      )}
      <div className="flex gap-2">
        <Button
          className="flex-1"
          size={ButtonSize.Medium}
          variant={ButtonVariant.Danger}
          disabled={answer.isPending}
          onClick={() => {
            answer.mutate({ isApproved: false })
          }}
        >
          Reject
        </Button>
        <Button
          className="flex-1"
          type="submit"
          size={ButtonSize.Medium}
          variant={ButtonVariant.Primary}
          icon={Check}
          isLoading={answer.isPending && answer.variables.isApproved}
          disabled={answer.isPending || wanted === ''}
        >
          Approve
        </Button>
      </div>
      {answer.isError && <ErrorText message={answer.error.message} />}
    </form>
  )
}
