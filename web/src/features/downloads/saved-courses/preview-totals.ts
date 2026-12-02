import type { ChapterPreview, LecturePreview } from '../../../api/types'

export interface PreviewTotals {
  readonly lectureCount: number
  readonly newLectureCount: number
  readonly newSeconds: number
}

export function isNewVideo(lecture: LecturePreview): boolean {
  return isNewLecture(lecture) && !lecture.isMainFilePresent
}

export function isNewLecture(lecture: LecturePreview): boolean {
  return lecture.isDownloadable && !lecture.isPresent
}

export function totalsOf(chapters: readonly ChapterPreview[]): PreviewTotals {
  const lectures = chapters.flatMap((chapter) => chapter.lectures)
  const newLectures = lectures.filter(isNewLecture)
  return {
    lectureCount: lectures.length,
    newLectureCount: newLectures.length,
    newSeconds: newLectures
      .filter(isNewVideo)
      .reduce((sum, lecture) => sum + (lecture.durationSeconds ?? 0), 0),
  }
}
