import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { apiClient } from './client'
import { ApiRequestError, QUERY_KEYS } from './queries'
import type { LearningBackup, LearningBackupStatus, RestoredLearning } from './types'

const BACKUP_POLL_MS = 30_000

export function useLearningBackupStatus(): UseQueryResult<LearningBackupStatus> {
  return useQuery({
    queryKey: QUERY_KEYS.learningBackupStatus,
    refetchInterval: BACKUP_POLL_MS,
    queryFn: async () => {
      const { data, response } = await apiClient.GET('/api/google/backup-status')
      if (data === undefined) throw new ApiRequestError('load the backup status', response.status)
      return data
    },
  })
}

export function useLearningBackups(): UseQueryResult<LearningBackup[]> {
  return useQuery({
    queryKey: QUERY_KEYS.learningBackups,
    refetchInterval: BACKUP_POLL_MS,
    queryFn: async () => {
      const { data, error, response } = await apiClient.GET('/api/google/backups')
      if (data === undefined)
        throw new ApiRequestError('list the backups', response.status, error.detail)
      return data
    },
  })
}

export async function restoreLearningBackup(backupId: string): Promise<RestoredLearning> {
  const { data, error, response } = await apiClient.POST('/api/google/backups/{backupId}/restore', {
    params: { path: { backupId } },
  })
  if (data === undefined)
    throw new ApiRequestError('restore the backup', response.status, error.detail)
  return data
}
