import type {
  ArchiveChapter,
  ArchiveDirection,
  ArchiveDownload,
  ArchivePlan,
} from '../../api/types'

export enum ArchiveMode {
  Send = 'send',
  Download = 'download',
  Remove = 'remove',
}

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

export function canDownload(chapter: ArchiveDownload): boolean {
  return chapter.missingFiles === 0
}

export function canRemove(chapter: ArchiveChapter): boolean {
  return chapter.archived && !chapter.changed
}

export function availableModes(plan: ArchivePlan): readonly ArchiveMode[] {
  const modes: ArchiveMode[] = []
  if (plan.chapters.length > 0) modes.push(ArchiveMode.Send)
  if (plan.downloads.length > 0) modes.push(ArchiveMode.Download)
  if (plan.chapters.some((chapter) => chapter.archived)) modes.push(ArchiveMode.Remove)
  return modes
}

export function initialMode(
  plan: ArchivePlan,
  lastDirection: ArchiveDirection | undefined,
): ArchiveMode {
  if (plan.chapters.length === 0) return ArchiveMode.Download
  const prefersDownload = lastDirection === 'download' || isUpToDate(plan)
  return prefersDownload && plan.downloads.some(canDownload)
    ? ArchiveMode.Download
    : ArchiveMode.Send
}

export function initialDownloads(plan: ArchivePlan): ReadonlySet<string> {
  if (plan.chapters.length > 0) return new Set()
  return new Set(plan.downloads.filter(canDownload).map((chapter) => chapter.dir))
}

export function selectedLocalBytes(plan: ArchivePlan, selected: ReadonlySet<string>): number {
  return plan.chapters
    .filter((chapter) => selected.has(chapter.dir))
    .reduce((total, chapter) => total + chapter.sizeBytes, 0)
}

export function chapterCount(count: number): string {
  return `${String(count)} ${count === 1 ? 'chapter' : 'chapters'}`
}

export function selectedDownloadBytes(plan: ArchivePlan, selected: ReadonlySet<string>): number {
  return plan.downloads
    .filter((chapter) => selected.has(chapter.dir))
    .reduce((total, chapter) => total + chapter.pendingBytes, 0)
}
