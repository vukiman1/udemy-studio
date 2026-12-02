import { describe, expect, it } from 'vitest'
import type { ChapterPreview } from '../../../api/types'
import { totalsOf } from './preview-totals'

const CHAPTERS: readonly ChapterPreview[] = [
  {
    index: 1,
    dir: '01 - Intro',
    lectures: [
      {
        number: 1,
        title: 'Have',
        kind: 'video',
        durationSeconds: 60,
        isMainFilePresent: true,
        isPresent: true,
        isDownloadable: true,
      },
      {
        number: 2,
        title: 'New',
        kind: 'video',
        durationSeconds: 120,
        isMainFilePresent: false,
        isPresent: false,
        isDownloadable: true,
      },
      {
        number: 4,
        title: 'No thumbnails',
        kind: 'video',
        durationSeconds: 300,
        isMainFilePresent: true,
        isPresent: false,
        isDownloadable: true,
      },
      {
        number: 3,
        title: 'Practice',
        kind: 'quiz',
        isMainFilePresent: false,
        isPresent: false,
        isDownloadable: false,
      },
    ],
  },
]

describe('totalsOf', () => {
  it('counts the time of videos a download would fetch, not of lectures missing only extras', () => {
    expect(totalsOf(CHAPTERS)).toEqual({ lectureCount: 4, newLectureCount: 2, newSeconds: 120 })
  })
})
