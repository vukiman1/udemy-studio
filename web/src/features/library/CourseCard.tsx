import { Archive, Cloud, CloudUpload, HardDriveUpload, Languages, Play } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { Link } from 'react-router'
import type {
  ArchivedCourse,
  ArchiveRun,
  CourseSummary,
  CourseTools,
  PublishRun,
} from '../../api/types'
import { coursePath, lecturePath } from '../../app/paths'
import { ProgressBar } from '../../app/ProgressBar'
import { Button, ButtonVariant } from '../../ui/Button'
import { ArchiveDialog } from '../archive/ArchiveDialog'
import { CompressionDialog } from '../compression/CompressionDialog'
import { formatBytes } from '../compression/format'
import { PublishDialog } from '../publish/PublishDialog'
import { TranslationDialog } from '../translation/TranslationDialog'
import { CourseThumb } from './CourseThumb'
import { CourseToolButton } from './CourseToolButton'
import {
  ToolState,
  archiveStatus,
  compressionStatus,
  publishStatus,
  translationStatus,
} from './tool-state'

export interface CoursePublish {
  readonly run: PublishRun | undefined
  readonly isPublished: boolean
}

export interface CourseArchive {
  readonly run: ArchiveRun | undefined
  readonly archived: ArchivedCourse | undefined
}

interface CourseCardProps {
  readonly course: CourseSummary
  readonly tools: CourseTools | undefined
  readonly publish: CoursePublish | undefined
  readonly archive: CourseArchive | undefined
}

enum OpenTool {
  Translation = 'translation',
  Compression = 'compression',
  Publish = 'publish',
  Archive = 'archive',
}

const PERCENT = 100
const BADGE =
  'inline-flex items-center gap-1 rounded-full bg-accent/15 px-2 py-0.5 text-xs font-semibold text-accent-soft'

export function CourseCard({ course, tools, publish, archive }: CourseCardProps): ReactElement {
  const [openTool, setOpenTool] = useState<OpenTool | undefined>(undefined)
  const translation = tools === undefined ? undefined : translationStatus(tools.translation)
  const compression = tools === undefined ? undefined : compressionStatus(tools.compression)
  const publishing =
    publish === undefined ? undefined : publishStatus(publish.run, publish.isPublished)
  const archiving = archive === undefined ? undefined : archiveStatus(archive.run, archive.archived)
  const running = [translation, compression, publishing, archiving].find(
    (status) => status?.state === ToolState.Running,
  )
  const resumeTo =
    course.resume === undefined
      ? coursePath(course.id)
      : lecturePath(course.resume.courseId, course.resume.lectureId)
  const close = (): void => {
    setOpenTool(undefined)
  }

  return (
    <article className="relative flex flex-wrap items-start gap-x-5 gap-y-3 overflow-hidden rounded-2xl bg-card p-3 md:items-center md:pr-5">
      <Link to={coursePath(course.id)} tabIndex={-1} aria-hidden="true">
        <CourseThumb course={course} className="block aspect-video w-24 rounded-[10px] md:w-40" />
      </Link>
      <div className="grid min-w-0 flex-1 gap-3.5 py-1.5 md:basis-72">
        <h2 className="m-0 text-[17px] leading-snug font-semibold wrap-anywhere">
          <Link to={coursePath(course.id)}>{course.title}</Link>
        </h2>
        <div className="grid gap-2">
          <ProgressBar
            completed={course.completedLectures}
            total={course.playableLectures}
            className="h-2 rounded"
          />
          <span className="flex flex-wrap items-center gap-x-2 text-[13px] text-muted">
            {course.completedLectures} / {course.playableLectures} lectures ·{' '}
            {formatBytes(course.sizeBytes)}
            {publish?.isPublished === true && (
              <span className={BADGE}>
                <Cloud className="size-3.5" aria-hidden="true" />
                R2
              </span>
            )}
            {archive?.archived !== undefined && (
              <span className={BADGE}>
                <HardDriveUpload className="size-3.5" aria-hidden="true" />
                {archiveBadge(archive.archived)}
              </span>
            )}
          </span>
        </div>
      </div>
      <div className="flex basis-full flex-wrap gap-2 md:basis-auto">
        <Button to={resumeTo} variant={ButtonVariant.Primary} icon={Play}>
          Continue
        </Button>
        {translation !== undefined && (
          <CourseToolButton
            icon={Languages}
            status={translation}
            onOpen={() => {
              setOpenTool(OpenTool.Translation)
            }}
          />
        )}
        {compression !== undefined && compression.state !== ToolState.Unavailable && (
          <CourseToolButton
            icon={Archive}
            status={compression}
            onOpen={() => {
              setOpenTool(OpenTool.Compression)
            }}
          />
        )}
        {publishing !== undefined && (
          <CourseToolButton
            icon={CloudUpload}
            status={publishing}
            onOpen={() => {
              setOpenTool(OpenTool.Publish)
            }}
          />
        )}
        {archiving !== undefined && (
          <CourseToolButton
            icon={HardDriveUpload}
            status={archiving}
            onOpen={() => {
              setOpenTool(OpenTool.Archive)
            }}
          />
        )}
      </div>
      {running !== undefined && (
        <div
          className="absolute bottom-0 left-0 h-[3px] bg-accent"
          style={{ width: `${String(Math.round(running.progress * PERCENT))}%` }}
          aria-hidden="true"
        />
      )}
      {openTool === OpenTool.Translation && tools !== undefined && (
        <TranslationDialog
          courseId={course.id}
          title={course.title}
          run={tools.translation.run}
          onClose={close}
        />
      )}
      {openTool === OpenTool.Compression && tools !== undefined && (
        <CompressionDialog
          courseId={course.id}
          title={course.title}
          run={tools.compression?.run}
          onClose={close}
        />
      )}
      {openTool === OpenTool.Publish && publish !== undefined && (
        <PublishDialog
          courseId={course.id}
          title={course.title}
          run={publish.run}
          onClose={close}
        />
      )}
      {openTool === OpenTool.Archive && archive !== undefined && (
        <ArchiveDialog
          courseId={course.id}
          title={course.title}
          run={archive.run}
          onClose={close}
        />
      )}
    </article>
  )
}

function archiveBadge({ archivedChapters, totalChapters }: ArchivedCourse): string {
  if (archivedChapters === totalChapters) return 'Drive'
  return `Drive ${String(archivedChapters)}/${String(totalChapters)}`
}
