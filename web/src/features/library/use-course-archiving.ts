import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { isArchiving, useArchiveRuns, useArchivedCourses } from '../../api/archive-queries'
import { useGoogleAccount } from '../../api/google-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { ArchivedCourse } from '../../api/types'
import type { CourseArchive } from './CourseCard'

interface CourseArchiving {
  readonly isSignedIn: boolean
  readonly isSessionExpired: boolean
  readonly isSettled: boolean
  readonly error: Error | null
  readonly onlyOnDrive: readonly ArchivedCourse[]
  readonly of: (courseId: string) => CourseArchive | undefined
}

export function useCourseArchiving(isLibraryCopy: boolean): CourseArchiving {
  const queryClient = useQueryClient()
  const account = useGoogleAccount(isLibraryCopy)
  const isSignedIn = isLibraryCopy && account.data?.state === 'signed_in'
  const runs = useArchiveRuns(isSignedIn)
  const archived = useArchivedCourses(isSignedIn)
  const isSessionExpired = isLibraryCopy && account.data?.state === 'expired'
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
      void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.archivedCourses })
    }
  }, [activeDownloads, queryClient])

  useEffect(() => {
    void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.archivedCourses })
    void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.archivePlans })
  }, [activeRuns, queryClient])

  return {
    isSignedIn,
    isSessionExpired,
    isSettled: !account.isLoading && !isSessionExpired && (!isSignedIn || archived.isSuccess),
    error: archived.error,
    onlyOnDrive: isSignedIn ? (archived.data ?? []).filter((course) => !course.isHere) : [],
    of: (courseId) => {
      if (!isSignedIn) return undefined
      return {
        run: runs.data?.find((run) => run.courseId === courseId),
        archived: archived.data?.find((course) => course.courseId === courseId),
      }
    },
  }
}
