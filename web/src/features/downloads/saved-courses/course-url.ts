const COURSE_PATH_PART = 'course'
const DRAFT_PATH_PART = 'draft'

// Mirrors the server's normalisation, so a job queued from a lecture link still matches its saved course.
export function normalizeCourseUrl(courseUrl: string): string | undefined {
  try {
    const parsed = new URL(courseUrl.trim())
    const parts = parsed.pathname.split('/').filter((part) => part !== '')
    if (parts[0] === COURSE_PATH_PART) parts.shift()
    while (parts[0] === DRAFT_PATH_PART) parts.shift()
    const slug = parts[0]
    return slug === undefined ? undefined : `${parsed.hostname.toLowerCase()}/${slug}`
  } catch {
    return undefined
  }
}

export function isSameCourse(left: string, right: string): boolean {
  const normalizedLeft = normalizeCourseUrl(left)
  return normalizedLeft !== undefined && normalizedLeft === normalizeCourseUrl(right)
}
