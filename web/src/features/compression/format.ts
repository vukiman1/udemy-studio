import { DISPLAY_LOCALE } from '../../app/display-locale'

const BYTES_PER_MEGABYTE = 1_000_000
const BYTES_PER_GIGABYTE = 1_000_000_000
const SIZE_FORMAT = new Intl.NumberFormat(DISPLAY_LOCALE, { maximumFractionDigits: 1 })

export function formatBytes(bytes: number): string {
  if (bytes >= BYTES_PER_GIGABYTE) return `${SIZE_FORMAT.format(bytes / BYTES_PER_GIGABYTE)} GB`
  return `${SIZE_FORMAT.format(bytes / BYTES_PER_MEGABYTE)} MB`
}
