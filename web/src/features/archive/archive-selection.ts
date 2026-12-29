import type { ArchiveChapter, ArchivePlan } from '../../api/types'

function needsSending(chapter: ArchiveChapter): boolean {
  return !chapter.archived || chapter.changed
}

export function initialSelection(plan: ArchivePlan): ReadonlySet<string> {
  return new Set(plan.chapters.filter(needsSending).map((chapter) => chapter.dir))
}

export function isUpToDate(plan: ArchivePlan): boolean {
  return plan.sharedPendingBytes === 0 && !plan.chapters.some(needsSending)
}

export function selectedPendingBytes(plan: ArchivePlan, selected: ReadonlySet<string>): number {
  if (selected.size === 0) return 0
  return plan.chapters
    .filter((chapter) => selected.has(chapter.dir))
    .reduce((total, chapter) => total + chapter.pendingBytes, plan.sharedPendingBytes)
}

export function fitsOnDrive(plan: ArchivePlan, pendingBytes: number): boolean {
  return plan.freeBytes === undefined || pendingBytes <= plan.freeBytes
}
