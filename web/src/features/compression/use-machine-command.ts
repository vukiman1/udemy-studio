import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { createMachineCommand } from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionMachine, CompressionSetupCommand } from '../../api/types'
import { useNow } from '../../app/use-now'

const MS_PER_SECOND = 1000

interface ShownCommand {
  readonly token: string
  readonly expiresAt: number
  readonly lifetimeSeconds: number
}

interface MachineCommand {
  readonly usable: { readonly token: string; readonly secondsLeft: number } | undefined
  readonly hasExpired: boolean
  readonly isPending: boolean
  readonly error: Error | null
  readonly make: () => void
}

export function useMachineCommand(
  machine: CompressionMachine | undefined,
  firstCommand: CompressionSetupCommand | undefined,
): MachineCommand {
  const queryClient = useQueryClient()
  const [shown, setShown] = useState<ShownCommand | undefined>(() =>
    firstCommand === undefined ? undefined : shownCommand(firstCommand),
  )
  const make = useMutation({
    mutationFn: async (machineId: string): Promise<ShownCommand> => {
      const command = shownCommand(await createMachineCommand(machineId))
      await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines })
      return command
    },
    onSuccess: setShown,
  })
  const isUnused = shown !== undefined && machine?.command === 'unused'
  const now = useNow(isUnused)
  const secondsLeft = shown === undefined ? 0 : secondsUntilExpiry(shown, now)
  return {
    usable: isUnused && secondsLeft > 0 ? { token: shown.token, secondsLeft } : undefined,
    hasExpired:
      shown !== undefined && (machine?.command === 'expired' || (isUnused && secondsLeft === 0)),
    isPending: make.isPending,
    error: make.error,
    make: () => {
      if (machine !== undefined) make.mutate(machine.id)
    },
  }
}

function shownCommand({ token, expiresInSeconds }: CompressionSetupCommand): ShownCommand {
  return {
    token,
    expiresAt: Date.now() + expiresInSeconds * MS_PER_SECOND,
    lifetimeSeconds: expiresInSeconds,
  }
}

function secondsUntilExpiry({ expiresAt, lifetimeSeconds }: ShownCommand, now: number): number {
  const seconds = Math.ceil((expiresAt - now) / MS_PER_SECOND)
  return Math.min(lifetimeSeconds, Math.max(0, seconds))
}
