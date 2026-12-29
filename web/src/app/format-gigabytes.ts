import { DISPLAY_LOCALE } from './display-locale'

const BYTES_PER_GIGABYTE = 1_000_000_000
const GIGABYTE_FORMAT = new Intl.NumberFormat(DISPLAY_LOCALE, { maximumFractionDigits: 1 })

export function formatGigabytes(bytes: number): string {
  return GIGABYTE_FORMAT.format(bytes / BYTES_PER_GIGABYTE)
}
