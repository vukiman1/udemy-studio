import type { LectureSummary } from '../../api/types'

export function chapterDurationSeconds(lectures: readonly LectureSummary[]): number | undefined {
  const videos = lectures.filter((lecture) => lecture.kind === 'video')
  const total = videos.reduce((sum, video) => sum + (video.durationSeconds ?? 0), 0)
  const isEveryLengthKnown = videos.every((video) => video.durationSeconds !== undefined)
  return videos.length > 0 && isEveryLengthKnown ? total : undefined
}
