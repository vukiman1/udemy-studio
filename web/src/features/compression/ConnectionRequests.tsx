import type { ReactElement } from 'react'
import type { CompressionMachines } from '../../api/types'
import { ConnectionRequest } from './ConnectionRequest'

interface ConnectionRequestsProps {
  readonly listed: CompressionMachines
}

export function ConnectionRequests({ listed }: ConnectionRequestsProps): ReactElement {
  return (
    <>
      {listed.requests.map((request) => (
        <ConnectionRequest key={request.id} request={request} machines={listed.machines} />
      ))}
    </>
  )
}
