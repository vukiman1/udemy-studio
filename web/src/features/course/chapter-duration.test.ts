import { describe, expect, it } from 'vitest'
import type { LectureSummary } from '../../api/types'
import { chapterDurationSeconds } from './chapter-duration'

function lecture(kind: LectureSummary['kind'], durationSeconds?: number): LectureSummary {
  return {
    id: `${kind}-${String(durationSeconds)}`,
    number: 1,
    title: 'Welcome',
    kind,
    hasVideo: kind === 'video',
    hasArticle: kind === 'article',
    subtitleLanguages: [],
    attachments: [],
    durationSeconds,
  }
}

describe('chapterDurationSeconds', () => {
  it('adds up the videos and ignores other lectures', () => {
    const lectures = [lecture('video', 347), lecture('article'), lecture('video', 181)]
    expect(chapterDurationSeconds(lectures)).toBe(528)
  })

  it('has no total when a video length is unknown', () => {
    expect(chapterDurationSeconds([lecture('video', 347), lecture('video')])).toBeUndefined()
  })

  it('has no total without any video', () => {
    expect(chapterDurationSeconds([lecture('article')])).toBeUndefined()
  })
})
