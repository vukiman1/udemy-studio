import type { ReactElement } from 'react'
import { useCompressionMachines } from '../../api/compression-queries'
import { useIsLibraryCopy } from '../../api/server-queries'
import { ConnectionRequest } from './ConnectionRequest'

export function ConnectionRequestToast(): ReactElement | null {
  return useIsLibraryCopy() ? <WaitingMachines /> : null
}

function WaitingMachines(): ReactElement | null {
  const machines = useCompressionMachines()
  const waiting = (machines.data?.machines ?? []).flatMap(({ name, request }) =>
    request === undefined ? [] : [{ name, request }],
  )
  if (waiting.length === 0) return null
  return (
    <section
      className="fixed inset-x-3 bottom-20 z-30 grid gap-2 motion-safe:animate-fade-in md:inset-x-auto md:right-6 md:bottom-6 md:w-[380px] [&>*]:shadow-[0_20px_60px_rgba(0,0,0,0.6)]"
      aria-label="Machines waiting for approval"
    >
      {waiting.map(({ name, request }) => (
        <ConnectionRequest
          key={request.id}
          title={`${name} wants to connect`}
          request={request}
          isStacked
        />
      ))}
    </section>
  )
}
