import { describe, expect, it } from 'vitest'
import { coversChapters, formatChapterFilter } from './chapter-filter'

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

describe('coversChapters', () => {
  it.each([
    [undefined, '5', true],
    ['5', undefined, false],
    ['4-6', '5', true],
    ['1-3,4-6', '2-5', true],
    ['5', '4-6', false],
    ['1-3,5', '2-5', false],
  ])('%s covering %s is %s', (wider, narrower, expected) => {
    expect(coversChapters(wider, narrower)).toBe(expected)
  })
})
