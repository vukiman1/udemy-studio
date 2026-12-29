import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { apiClient } from './client'
import { ApiRequestError, QUERY_KEYS } from './queries'
import type {
  ArchivedCourse,
  ArchiveDirection,
  ArchivePlan,
  ArchiveRemoval,
  ArchiveRun,
} from './types'

const ACTIVE_POLL_MS = 2000

export function isArchiving(run: ArchiveRun): boolean {
  return run.state === 'queued' || run.state === 'running'
}

export function useArchivedCourses(isEnabled: boolean): UseQueryResult<ArchivedCourse[]> {
  return useQuery({
    queryKey: QUERY_KEYS.archivedCourses,
    enabled: isEnabled,
    queryFn: async () => {
      const { data, response } = await apiClient.GET('/api/archive')
      if (data === undefined)
        throw new ApiRequestError('list the courses on Drive', response.status)
      return data
    },
  })
}

export function useArchiveRuns(isEnabled: boolean): UseQueryResult<ArchiveRun[]> {
  return useQuery({
    queryKey: QUERY_KEYS.archiveRuns,
    enabled: isEnabled,
    refetchInterval: (query) =>
      query.state.data?.some(isArchiving) === true ? ACTIVE_POLL_MS : false,
    queryFn: async () => {
      const { data, response } = await apiClient.GET('/api/archive/runs')
      if (data === undefined) throw new ApiRequestError('load the Drive transfers', response.status)
      return data
    },
  })
}

export function useArchivePlan(courseId: string): UseQueryResult<ArchivePlan> {
  return useQuery({
    queryKey: QUERY_KEYS.archivePlan(courseId),
    gcTime: 0,
    queryFn: async ({ client }) => {
      const { data, error, response } = await apiClient.GET(
        '/api/courses/{courseId}/archive/plan',
        { params: { path: { courseId } } },
      )
      if (data === undefined)
        throw new ApiRequestError(`compare ${courseId} with Drive`, response.status, error.detail)
      void client.invalidateQueries({ queryKey: QUERY_KEYS.archivedCourses })
      return data
    },
  })
}

async function startArchive(courseId: string, chapters: readonly string[]): Promise<ArchiveRun> {
  const { data, error, response } = await apiClient.POST('/api/courses/{courseId}/archive', {
    params: { path: { courseId } },
    body: { chapters: [...chapters] },
  })
  if (data === undefined)
    throw new ApiRequestError(`send ${courseId} to Drive`, response.status, error.detail)
  return data
}

async function downloadFromArchive(
  courseId: string,
  chapters: readonly string[],
): Promise<ArchiveRun> {
  const { data, error, response } = await apiClient.POST(
    '/api/courses/{courseId}/archive/download',
    { params: { path: { courseId } }, body: { chapters: [...chapters] } },
  )
  if (data === undefined)
    throw new ApiRequestError(`download ${courseId} from Drive`, response.status, error.detail)
  return data
}

export function startTransfer(
  courseId: string,
  direction: ArchiveDirection,
  chapters: readonly string[],
): Promise<ArchiveRun> {
  const start = direction === 'upload' ? startArchive : downloadFromArchive
  return start(courseId, chapters)
}

export async function cancelArchive(courseId: string): Promise<void> {
  const { error, response } = await apiClient.DELETE('/api/courses/{courseId}/archive', {
    params: { path: { courseId } },
  })
  if (!response.ok)
    throw new ApiRequestError('stop the Drive transfer', response.status, error?.detail)
}

export async function removeFromThisMachine(
  courseId: string,
  chapters: readonly string[],
): Promise<ArchiveRemoval> {
  const { data, error, response } = await apiClient.POST('/api/courses/{courseId}/archive/remove', {
    params: { path: { courseId } },
    body: { chapters: [...chapters] },
  })
  if (data === undefined)
    throw new ApiRequestError(`remove chapters of ${courseId}`, response.status, error.detail)
  return data
}

export async function refreshArchive(): Promise<void> {
  const { error, response } = await apiClient.POST('/api/archive/refresh')
  if (!response.ok)
    throw new ApiRequestError('refresh the courses on Drive', response.status, error?.detail)
}
