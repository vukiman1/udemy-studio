import { HardDriveDownload } from 'lucide-react'
import type { ReactElement } from 'react'
import type { ArchivedCourse, ArchiveRun } from '../../api/types'
import { chapterCount } from '../archive/archive-selection'
import { formatBytes } from '../compression/format'
import { CourseThumb } from './CourseThumb'
import { CourseToolButton } from './CourseToolButton'
import { onDriveStatus } from './tool-state'

interface OnDriveSectionProps {
  readonly courses: readonly ArchivedCourse[]
  readonly runOf: (courseId: string) => ArchiveRun | undefined
  readonly onOpen: (course: ArchivedCourse) => void
}

const HEADING_ID = 'on-drive-heading'

export function OnDriveSection({ courses, runOf, onOpen }: OnDriveSectionProps): ReactElement {
  return (
    <section className="grid gap-4" aria-labelledby={HEADING_ID}>
      <h2 id={HEADING_ID} className="m-0 text-xl font-semibold">
        On Drive
      </h2>
      <ul className="m-0 grid list-none gap-3 p-0">
        {courses.map((course) => (
          <li
            key={course.courseId}
            className="flex flex-wrap items-center gap-x-5 gap-y-3 rounded-2xl bg-card p-3 md:pr-5"
          >
            <CourseThumb
              course={{ id: course.courseId, title: course.title, coverUrl: course.coverUrl }}
              className="aspect-video w-24 rounded-[10px]"
            />
            <div className="grid min-w-0 flex-1 gap-1">
              <h3 className="m-0 text-[15px] leading-snug font-semibold wrap-anywhere">
                {course.title}
              </h3>
              <span className="text-[13px] text-muted">
                {chapterCount(course.archivedChapters)} · {formatBytes(course.sizeBytes)} on Drive
              </span>
            </div>
            <div className="basis-full md:basis-auto">
              <CourseToolButton
                icon={HardDriveDownload}
                status={onDriveStatus(runOf(course.courseId))}
                onOpen={() => {
                  onOpen(course)
                }}
              />
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}
