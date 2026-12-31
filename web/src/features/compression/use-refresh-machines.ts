import { useQueryClient } from '@tanstack/react-query'
import { QUERY_KEYS } from '../../api/queries'

export function useRefreshMachines(): () => Promise<void> {
  const queryClient = useQueryClient()
  return async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionMachines }),
      queryClient.invalidateQueries({ queryKey: QUERY_KEYS.compressionEvents }),
    ])
  }
}
