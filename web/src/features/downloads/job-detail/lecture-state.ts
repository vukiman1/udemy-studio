export const LECTURE_STATE = {
  active: 'active',
  done: 'done',
  skipped: 'skipped',
  failed: 'failed',
} as const

export const FINISHED_STATES: readonly string[] = [LECTURE_STATE.done, LECTURE_STATE.skipped]

// A chapter being downloaded opens by itself, and a click flips whatever it would have done.
export function isChapterOpen(hasActiveLecture: boolean, wasToggled: boolean): boolean {
  return hasActiveLecture ? !wasToggled : wasToggled
}
