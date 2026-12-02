import { describe, expect, it } from 'vitest'
import { formatChapterFilter } from './chapter-filter'

describe('formatChapterFilter', () => {
  it('merges neighbouring chapters into ranges', () => {
    expect(formatChapterFilter(new Set([1, 3, 4, 5, 7]), 9)).toBe('1,3-5,7')
  })

  it('asks for every chapter when all of them are selected', () => {
    expect(formatChapterFilter(new Set([1, 2, 3]), 3)).toBeUndefined()
  })

  it('lists a single chapter by itself', () => {
    expect(formatChapterFilter(new Set([2]), 4)).toBe('2')
  })
})
