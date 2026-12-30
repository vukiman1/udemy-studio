import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { apiClient } from './client'
import { ApiRequestError, QUERY_KEYS } from './queries'
import type {
  CompressionMachine,
  CompressionMachineEvent,
  CompressionMachines,
  CompressionPlan,
  CompressionRun,
  CompressionSetupCommand,
  CompressionStagedResult,
  CompressionStagedVideo,
} from './types'

const MACHINES_POLL_MS = 5_000
const SERVICE_UNAVAILABLE = 503

function isUnavailable(error: Error | null): boolean {
  return error instanceof ApiRequestError && error.status === SERVICE_UNAVAILABLE
}

export function isCompressing(run: CompressionRun | undefined): boolean {
  return run?.state === 'queued' || run?.state === 'running'
}

export function useCompressionPlan(courseId: string): UseQueryResult<CompressionPlan> {
  return useQuery({
    queryKey: QUERY_KEYS.compressionPlan(courseId),
    gcTime: 0,
    queryFn: async () => {
      const { data, error, response } = await apiClient.GET(
        '/api/courses/{courseId}/compression/plan',
        {
          params: { path: { courseId } },
        },
      )
      if (data === undefined)
        throw new ApiRequestError(`plan compression of ${courseId}`, response.status, error.detail)
      return data
    },
  })
}

export async function startCompression(
  courseId: string,
  chapters: readonly string[],
): Promise<CompressionRun> {
  const { data, error, response } = await apiClient.POST('/api/courses/{courseId}/compression', {
    params: { path: { courseId } },
    body: { chapters: [...chapters] },
  })
  if (data === undefined)
    throw new ApiRequestError(`start compression of ${courseId}`, response.status, error.detail)
  return data
}

export async function cancelCompression(courseId: string): Promise<void> {
  const { error, response } = await apiClient.DELETE('/api/courses/{courseId}/compression', {
    params: { path: { courseId } },
  })
  if (!response.ok)
    throw new ApiRequestError(`cancel compression of ${courseId}`, response.status, error?.detail)
}

export function useCompressionMachines(): UseQueryResult<CompressionMachines> {
  return useQuery({
    queryKey: QUERY_KEYS.compressionMachines,
    refetchInterval: ({ state }) => (isUnavailable(state.error) ? false : MACHINES_POLL_MS),
    queryFn: async () => {
      const { data, error, response } = await apiClient.GET('/api/compression/machines')
      if (data === undefined)
        throw new ApiRequestError('list machines', response.status, error.detail)
      return data
    },
  })
}

export async function addMachine(name: string): Promise<CompressionMachine> {
  const { data, error, response } = await apiClient.POST('/api/compression/machines', {
    body: { name },
  })
  if (data === undefined)
    throw new ApiRequestError(`add machine ${name}`, response.status, error.detail)
  return data
}

export async function setMergesAutomatically(
  machineId: string,
  mergesAutomatically: boolean,
): Promise<void> {
  const { error, response } = await apiClient.PATCH('/api/compression/machines/{machineId}', {
    params: { path: { machineId } },
    body: { mergesAutomatically },
  })
  if (!response.ok) throw new ApiRequestError('change the machine', response.status, error?.detail)
}

export async function removeMachine(machineId: string): Promise<void> {
  const { error, response } = await apiClient.DELETE('/api/compression/machines/{machineId}', {
    params: { path: { machineId } },
  })
  if (!response.ok) throw new ApiRequestError('remove the machine', response.status, error?.detail)
}

export async function createMachineCommand(machineId: string): Promise<CompressionSetupCommand> {
  const { data, error, response } = await apiClient.POST(
    '/api/compression/machines/{machineId}/command',
    { params: { path: { machineId } } },
  )
  if (data === undefined) throw new ApiRequestError('make a command', response.status, error.detail)
  return data
}

export async function answerConnectionRequest(
  requestId: string,
  isApproved: boolean,
): Promise<void> {
  const { error, response } = await apiClient.POST('/api/compression/requests/{requestId}', {
    params: { path: { requestId } },
    body: { isApproved },
  })
  if (!response.ok) throw new ApiRequestError('answer the machine', response.status, error?.detail)
}

export function useStagedCompressions(): UseQueryResult<readonly CompressionStagedVideo[]> {
  return useQuery({
    queryKey: QUERY_KEYS.compressionStaged,
    refetchInterval: MACHINES_POLL_MS,
    queryFn: async () => {
      const { data, error, response } = await apiClient.GET('/api/compression/staged')
      if (data === undefined)
        throw new ApiRequestError('list videos waiting to merge', response.status, error.detail)
      return data.videos
    },
  })
}

export function useMachineEvents(
  machine: string,
): UseQueryResult<readonly CompressionMachineEvent[]> {
  return useQuery({
    queryKey: [...QUERY_KEYS.compressionEvents, machine],
    refetchInterval: MACHINES_POLL_MS,
    queryFn: async () => {
      const { data, error, response } = await apiClient.GET('/api/compression/events', {
        params: { query: { machine } },
      })
      if (data === undefined)
        throw new ApiRequestError('read the history', response.status, error.detail)
      return data.events
    },
  })
}

export async function mergeStaged(ids: readonly string[]): Promise<CompressionStagedResult> {
  const { data, error, response } = await apiClient.POST('/api/compression/staged/merge', {
    body: { ids: [...ids] },
  })
  if (data === undefined) throw new ApiRequestError('merge', response.status, error.detail)
  return data
}

export async function discardStaged(ids: readonly string[]): Promise<CompressionStagedResult> {
  const { data, error, response } = await apiClient.POST('/api/compression/staged/discard', {
    body: { ids: [...ids] },
  })
  if (data === undefined) throw new ApiRequestError('discard', response.status, error.detail)
  return data
}
