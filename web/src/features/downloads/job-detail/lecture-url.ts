const LECTURE_PATH = 'learn/lecture'

export function lectureUrl(courseUrl: string, lectureId: number): string | undefined {
  try {
    const parsed = new URL(courseUrl.trim())
    const parts = parsed.pathname.split('/').filter((part) => part !== '')
    const courseIndex = parts.indexOf('course')
    const slug = parts[courseIndex + 1]
    if (courseIndex === -1 || slug === undefined) return undefined
    return `${parsed.origin}/course/${slug}/${LECTURE_PATH}/${String(lectureId)}`
  } catch {
    return undefined
  }
}
