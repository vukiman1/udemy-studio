import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { isArchiving, useArchiveRuns, useArchivedCourses } from '../../api/archive-queries'
import { useGoogleAccount } from '../../api/google-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CourseArchive } from './CourseCard'

export function useCourseArchiving(
  isLibraryCopy: boolean,
): (courseId: string) => CourseArchive | undefined {
  const queryClient = useQueryClient()
  const account = useGoogleAccount(isLibraryCopy)
  const isSignedIn = isLibraryCopy && account.data?.state === 'signed_in'
  const runs = useArchiveRuns(isSignedIn)
  const archived = useArchivedCourses(isSignedIn)
  const activeRuns = (runs.data ?? [])
    .filter(isArchiving)
    .map((run) => run.courseId)
    .join()
  const activeDownloads = (runs.data ?? [])
    .filter((run) => isArchiving(run) && run.direction === 'download')
    .map((run) => `${run.courseId}:${String(run.finishedChapters)}`)
    .join()

  useEffect(() => {
    if (activeDownloads === '') return undefined
    return () => {
      void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.courses })
      void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.courseDetails })
    }
  }, [activeDownloads, queryClient])

  useEffect(() => {
    void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.archivedCourses })
    void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.archivePlans })
  }, [activeRuns, queryClient])

  return (courseId) => {
    if (!isSignedIn) return undefined
    return {
      run: runs.data?.find((run) => run.courseId === courseId),
      archived: archived.data?.find((course) => course.courseId === courseId),
    }
  }
}
