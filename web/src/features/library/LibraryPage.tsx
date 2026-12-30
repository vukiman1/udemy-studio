import { Book, Download, WifiOff } from 'lucide-react'
import type { ReactElement } from 'react'
import { refreshArchive } from '../../api/archive-queries'
import { useCourseTools } from '../../api/library-tools-queries'
import { ApiRequestError, useCourses } from '../../api/queries'
import { refreshLibrary, useIsCloudCopy, useIsLibraryCopy } from '../../api/server-queries'
import { DialogName, useOpenDialog } from '../../app/open-dialog'
import { DOWNLOADS_PATH } from '../../app/paths'
import { StaleDataNotice } from '../../app/StaleDataNotice'
import { Button, ButtonVariant } from '../../ui/Button'
import { EmptyState } from '../../ui/EmptyState'
import { ArchiveDialog } from '../archive/ArchiveDialog'
import { CourseCard } from './CourseCard'
import { OnDriveExpired } from './OnDriveExpired'
import { OnDriveSection } from './OnDriveSection'
import { PublishedCourseBanner } from './PublishedCourseBanner'
import { RefreshLibraryButton } from './RefreshLibraryButton'
import { useCourseArchiving } from './use-course-archiving'
import { useCoursePublishing } from './use-course-publishing'

const SKELETON_ROWS = ['first', 'second', 'third'] as const

export function LibraryPage(): ReactElement {
  const courses = useCourses()
  const isLibraryCopy = useIsLibraryCopy()
  const isCloudCopy = useIsCloudCopy()
  const tools = useCourseTools(isLibraryCopy)
  const publishing = useCoursePublishing(isLibraryCopy)
  const archiving = useCourseArchiving(isLibraryCopy)
  const dialog = useOpenDialog()
  const driveCourseId = dialog.name === DialogName.Drive ? dialog.id : undefined
  const drive = driveCourseId === undefined ? undefined : archiving.of(driveCourseId)
  // A course may be here, on Drive or both, and moves between them while the dialog is open.
  const driveTitle =
    drive?.archived?.title ?? courses.data?.find((course) => course.id === driveCourseId)?.title

  return (
    <main className="grid gap-7 px-5 py-8 md:px-10 md:py-10">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="m-0 text-[30px] font-semibold">Library</h1>
        {isCloudCopy && <RefreshLibraryButton onRefresh={refreshLibrary} />}
        {archiving.isSignedIn && <RefreshLibraryButton onRefresh={refreshArchive} />}
      </div>
      {publishing.isConfigured && (
        <PublishedCourseBanner published={publishing.published} usage={publishing.usage} />
      )}
      {courses.data === undefined ? (
        courses.isError ? (
          <LoadFailure
            error={courses.error}
            onRetry={() => {
              void courses.refetch()
            }}
          />
        ) : (
          <LibrarySkeleton />
        )
      ) : (
        <>
          {courses.isError && <StaleDataNotice error={courses.error} />}
          {courses.data.length === 0 &&
            archiving.isSettled &&
            archiving.onlyOnDrive.length === 0 && (
              <EmptyState
                icon={Book}
                title="No courses yet"
                body="Download a course to start."
                action={
                  <Button to={DOWNLOADS_PATH} variant={ButtonVariant.Primary} icon={Download}>
                    Download a course
                  </Button>
                }
              />
            )}
          {courses.data.length > 0 && (
            <ul className="stagger-children m-0 grid list-none gap-[22px] p-0">
              {courses.data.map((course) => (
                <li key={course.id}>
                  <CourseCard
                    course={course}
                    tools={tools.data?.find((entry) => entry.courseId === course.id)}
                    publish={publishing.of(course.id)}
                    archive={archiving.of(course.id)}
                    onOpenArchive={() => {
                      dialog.open(DialogName.Drive, course.id)
                    }}
                  />
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {archiving.error !== null && (
        <p className="m-0 text-[13px] text-danger" role="alert">
          {archiving.error.message}
        </p>
      )}
      {archiving.isSessionExpired && <OnDriveExpired />}
      {archiving.onlyOnDrive.length > 0 && (
        <OnDriveSection
          courses={archiving.onlyOnDrive}
          runOf={(courseId) => archiving.of(courseId)?.run}
          onOpen={(course) => {
            dialog.open(DialogName.Drive, course.courseId)
          }}
        />
      )}
      {driveCourseId !== undefined && drive !== undefined && driveTitle !== undefined && (
        <ArchiveDialog
          courseId={driveCourseId}
          title={driveTitle}
          run={drive.run}
          onClose={dialog.close}
        />
      )}
    </main>
  )
}

interface LoadFailureProps {
  readonly error: Error
  readonly onRetry: () => void
}

function LoadFailure({ error, onRetry }: LoadFailureProps): ReactElement {
  const isUnreachable = !(error instanceof ApiRequestError)
  return (
    <EmptyState
      icon={WifiOff}
      isError
      title={isUnreachable ? 'Cannot reach udemy-studio' : 'Could not load the library'}
      body={isUnreachable ? 'Check the server is running, then reload.' : error.message}
      action={
        <Button variant={ButtonVariant.Primary} onClick={onRetry}>
          Reload
        </Button>
      }
    />
  )
}

function LibrarySkeleton(): ReactElement {
  return (
    <ul className="m-0 grid list-none gap-[22px] p-0" aria-label="Loading library…">
      {SKELETON_ROWS.map((row) => (
        <li key={row} className="flex animate-pulse items-center gap-5 rounded-2xl bg-card p-3">
          <div className="aspect-video w-24 rounded-[10px] bg-surface-raised md:w-40" />
          <div className="grid flex-1 gap-3">
            <div className="h-4 w-2/5 rounded bg-surface-raised" />
            <div className="h-2 rounded bg-surface-raised" />
            <div className="h-3 w-1/4 rounded bg-surface-raised" />
          </div>
        </li>
      ))}
    </ul>
  )
}
