import { DISPLAY_LOCALE } from '../../app/display-locale'

const BACKUP_TIME_FORMAT = new Intl.DateTimeFormat(DISPLAY_LOCALE, {
  day: 'numeric',
  month: 'short',
  hour: '2-digit',
  minute: '2-digit',
})

export function backupTime(moment: string): string {
  return BACKUP_TIME_FORMAT.format(new Date(moment))
}

export function learningCounts(lectures: number, notes: number): string {
  return `${counted(lectures, 'lecture')} · ${counted(notes, 'note')}`
}

function counted(count: number, noun: string): string {
  return `${String(count)} ${noun}${count === 1 ? '' : 's'}`
}
