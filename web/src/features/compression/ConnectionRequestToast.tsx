import type { ReactElement } from 'react'
import { useCompressionMachines } from '../../api/compression-queries'
import { useIsLibraryCopy } from '../../api/server-queries'
import { ConnectionRequests } from './ConnectionRequests'

export function ConnectionRequestToast(): ReactElement | null {
  return useIsLibraryCopy() ? <WaitingMachines /> : null
}

function WaitingMachines(): ReactElement | null {
  const machines = useCompressionMachines()
  if (machines.data === undefined || machines.data.requests.length === 0) return null
  return (
    <section
      className="fixed inset-x-3 bottom-20 z-30 grid max-h-[calc(100dvh-7rem)] gap-3 overflow-y-auto motion-safe:animate-fade-in md:inset-x-auto md:right-6 md:bottom-6 md:w-[380px] [&>*]:shadow-[0_20px_60px_rgba(0,0,0,0.6)]"
      aria-label="Machines waiting for approval"
    >
      <ConnectionRequests listed={machines.data} />
    </section>
  )
}
