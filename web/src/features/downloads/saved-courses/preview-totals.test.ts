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
        isPresent: true,
        isDownloadable: true,
      },
      {
        number: 2,
        title: 'New',
        kind: 'video',
        durationSeconds: 120,
        isPresent: false,
        isDownloadable: true,
      },
      { number: 3, title: 'Practice', kind: 'quiz', isPresent: false, isDownloadable: false },
    ],
  },
]

describe('totalsOf', () => {
  it('counts only lectures a download would fetch', () => {
    expect(totalsOf(CHAPTERS)).toEqual({ lectureCount: 3, newLectureCount: 1, newSeconds: 120 })
  })
})
