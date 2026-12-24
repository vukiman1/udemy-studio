interface ChapterRange {
  readonly first: number
  readonly last: number
}

function toRanges(sortedChapters: readonly number[]): ChapterRange[] {
  const ranges: ChapterRange[] = []
  for (const chapter of sortedChapters) {
    const previous = ranges.at(-1)
    if (previous !== undefined && previous.last + 1 === chapter) {
      ranges[ranges.length - 1] = { first: previous.first, last: chapter }
    } else {
      ranges.push({ first: chapter, last: chapter })
    }
  }
  return ranges
}

// The server reads "1,3-5" as chapters 1, 3, 4 and 5; undefined asks for every chapter.
export function formatChapterFilter(
  selected: ReadonlySet<number>,
  chapterCount: number,
): string | undefined {
  if (selected.size === chapterCount) return undefined
  const sorted = [...selected].sort((left, right) => left - right)
  return toRanges(sorted)
    .map(({ first, last }) => (first === last ? String(first) : `${String(first)}-${String(last)}`))
    .join(',')
}

export function coversChapters(wider: string | undefined, narrower: string | undefined): boolean {
  if (wider === undefined) return true
  if (narrower === undefined) return false
  const available = parseChapterRanges(wider)
  return parseChapterRanges(narrower).every((range) => isRangeCovered(range, available))
}

function parseChapterRanges(filter: string): ChapterRange[] {
  return filter.split(',').map((part) => {
    const [first, last = first] = part.split('-').map(Number)
    return { first: first ?? NaN, last: last ?? NaN }
  })
}

function isRangeCovered(range: ChapterRange, available: readonly ChapterRange[]): boolean {
  let nextChapter = range.first
  while (nextChapter <= range.last) {
    const covering = available.find(
      ({ first, last }) => first <= nextChapter && nextChapter <= last,
    )
    if (covering === undefined) return false
    nextChapter = covering.last + 1
  }
  return true
}
