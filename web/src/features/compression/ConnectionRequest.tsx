import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, Laptop } from 'lucide-react'
import type { ReactElement } from 'react'
import { answerConnectionRequest } from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionConnectionRequest, CompressionHost } from '../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { ErrorText } from './ErrorText'

const SYSTEM_NAMES: Readonly<Record<string, string>> = {
  darwin: 'macOS',
  linux: 'Linux',
  windows: 'Windows',
}

interface ConnectionRequestProps {
  readonly title: string
  readonly request: CompressionConnectionRequest
  readonly isStacked?: boolean
}

export function ConnectionRequest({
  title,
  request,
  isStacked = false,
}: ConnectionRequestProps): ReactElement {
  const queryClient = useQueryClient()
  const answer = useMutation({
    mutationFn: (isApproved: boolean) => answerConnectionRequest(request.id, isApproved),
    onSettled: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines }),
        queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionEvents }),
      ]),
  })
  const buttonWidth = isStacked ? 'flex-1' : ''
  return (
    <div
      className="flex flex-wrap items-center gap-3.5 rounded-2xl bg-surface-raised p-4 text-sm ring-[1.5px] ring-accent ring-inset"
      role="group"
      aria-label={title}
    >
      <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-accent/20 text-accent-soft">
        <Laptop className="size-5" aria-hidden="true" />
      </span>
      <div className="grid min-w-0 flex-1 basis-48 gap-0.5 wrap-anywhere">
        <p className="text-[15px] font-bold">{title}</p>
        <p className="text-[13px] text-muted">{describeHost(request.host)}</p>
      </div>
      <div className={`flex gap-2 ${isStacked ? 'w-full' : ''}`}>
        <Button
          className={buttonWidth}
          size={ButtonSize.Large}
          variant={ButtonVariant.Danger}
          disabled={answer.isPending}
          onClick={() => {
            answer.mutate(false)
          }}
        >
          Reject
        </Button>
        <Button
          className={buttonWidth}
          size={ButtonSize.Large}
          variant={ButtonVariant.Primary}
          icon={Check}
          isLoading={answer.isPending && answer.variables}
          disabled={answer.isPending}
          onClick={() => {
            answer.mutate(true)
          }}
        >
          Approve
        </Button>
      </div>
      {answer.isError && <ErrorText message={answer.error.message} />}
    </div>
  )
}

function describeHost({ name, os, cores }: CompressionHost): string {
  const parts = [name, SYSTEM_NAMES[os] ?? os, cores > 0 ? `${String(cores)} cores` : '']
  return parts.filter((part) => part !== '').join(' · ')
}
