import {
  Archive,
  CirclePlay,
  Cloud,
  CloudUpload,
  HardDriveUpload,
  Languages,
  Play,
  Server,
  type LucideIcon,
} from 'lucide-react'
import type { ReactElement, ReactNode } from 'react'
import { Link } from 'react-router'
import type {
  ArchivedCourse,
  ArchiveRun,
  CourseSummary,
  CourseTools,
  PublishRun,
} from '../../api/types'
import { DialogName, useOpenDialog } from '../../app/open-dialog'
import { coursePath, lecturePath } from '../../app/paths'
import { ProgressBar } from '../../app/ProgressBar'
import { Button, ButtonVariant } from '../../ui/Button'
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
  readonly onOpenArchive: () => void
}

const PERCENT = 100

export function CourseCard({
  course,
  tools,
  publish,
  archive,
  onOpenArchive,
}: CourseCardProps): ReactElement {
  const dialog = useOpenDialog()
  const openTool = dialog.id === course.id ? dialog.name : undefined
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
          <CourseFacts course={course} publish={publish} archived={archive?.archived} />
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
              dialog.open(DialogName.Translate, course.id)
            }}
          />
        )}
        {compression !== undefined && compression.state !== ToolState.Unavailable && (
          <CourseToolButton
            icon={Archive}
            status={compression}
            onOpen={() => {
              dialog.open(DialogName.Compress, course.id)
            }}
          />
        )}
        {publishing !== undefined && (
          <CourseToolButton
            icon={CloudUpload}
            status={publishing}
            onOpen={() => {
              dialog.open(DialogName.Publish, course.id)
            }}
          />
        )}
        {archiving !== undefined && (
          <CourseToolButton icon={HardDriveUpload} status={archiving} onOpen={onOpenArchive} />
        )}
      </div>
      {running !== undefined && (
        <div
          className="absolute bottom-0 left-0 h-[3px] bg-accent"
          style={{ width: `${String(Math.round(running.progress * PERCENT))}%` }}
          aria-hidden="true"
        />
      )}
      {openTool === DialogName.Translate && tools !== undefined && (
        <TranslationDialog
          courseId={course.id}
          title={course.title}
          run={tools.translation.run}
          onClose={dialog.close}
        />
      )}
      {openTool === DialogName.Compress && tools !== undefined && (
        <CompressionDialog
          courseId={course.id}
          title={course.title}
          run={tools.compression?.run}
          onClose={dialog.close}
        />
      )}
      {openTool === DialogName.Publish && publish !== undefined && (
        <PublishDialog
          courseId={course.id}
          title={course.title}
          run={publish.run}
          onClose={dialog.close}
        />
      )}
    </article>
  )
}

interface CourseFactsProps {
  readonly course: CourseSummary
  readonly publish: CoursePublish | undefined
  readonly archived: ArchivedCourse | undefined
}

function CourseFacts({ course, publish, archived }: CourseFactsProps): ReactElement {
  const total = archived?.totalChapters ?? 0
  const here = total - (archived?.awayChapters ?? 0)
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-[13px] text-muted">
      <Fact icon={CirclePlay}>
        {course.completedLectures} / {course.playableLectures}
        <span className="sr-only"> lectures</span>
      </Fact>
      <Fact icon={Server}>{`Local ${formatBytes(course.sizeBytes)}${share(here, total)}`}</Fact>
      {archived !== undefined && (
        <Fact icon={HardDriveUpload}>
          {`Drive ${formatBytes(archived.sizeBytes)}${share(archived.archivedChapters, total)}`}
        </Fact>
      )}
      {publish?.isPublished === true && <Fact icon={Cloud}>R2</Fact>}
    </div>
  )
}

interface FactProps {
  readonly icon: LucideIcon
  readonly children: ReactNode
}

function Fact({ icon: Icon, children }: FactProps): ReactElement {
  return (
    <span className="flex items-center gap-1.5 whitespace-nowrap tabular-nums">
      <Icon className="size-3.5 shrink-0" aria-hidden="true" />
      <span>{children}</span>
    </span>
  )
}

// share says how many chapters a size covers, when it is not all of them.
function share(chapters: number, total: number): string {
  return chapters < total ? ` (${String(chapters)}/${String(total)})` : ''
}
