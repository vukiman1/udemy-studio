import type { CompressionHost, CompressionHostUse, CompressionMachineLoad } from '../../api/types'

const BYTES_PER_GIBIBYTE = 1024 ** 3
const SEPARATOR = ' · '

const THERMAL_LABELS: Readonly<
  Record<NonNullable<CompressionMachineLoad['thermalState']>, string>
> = {
  normal: 'Normal',
  warm: 'Warm',
  hot: 'Hot',
  veryHot: 'Very hot',
}

export function describeHost({ os, cpu, cores, memoryBytes }: CompressionHost): string {
  return joined([
    os,
    cpu,
    cores > 0 && `${String(cores)} cores`,
    memoryBytes !== undefined && `${gibibytes(memoryBytes)} GB`,
  ])
}

export function describeUse(
  { cpuPercent, freeMemoryBytes }: CompressionHostUse,
  { memoryBytes }: CompressionHost,
): string {
  return joined([
    cpuPercent !== undefined && `CPU ${String(Math.round(cpuPercent))}% busy`,
    freeMemoryBytes !== undefined &&
      memoryBytes !== undefined &&
      `${gibibytes(freeMemoryBytes)} of ${gibibytes(memoryBytes)} GB free`,
  ])
}

export function describeLoad({
  cpuPercent,
  encodePercent,
  celsius,
  thermalState,
}: CompressionMachineLoad): string {
  const cpu = Math.round(cpuPercent)
  const encode = encodePercent === undefined ? undefined : Math.min(cpu, Math.round(encodePercent))
  return joined([
    `CPU ${String(cpu)}%`,
    encode !== undefined && `compression ${String(encode)}%`,
    encode !== undefined && `other apps ${String(cpu - encode)}%`,
    celsius !== undefined && `${String(Math.round(celsius))}°C`,
    celsius === undefined && thermalState !== undefined && THERMAL_LABELS[thermalState],
  ])
}

function gibibytes(bytes: number): string {
  return String(Math.round(bytes / BYTES_PER_GIBIBYTE))
}

function joined(parts: readonly (string | false | undefined)[]): string {
  return parts.filter((part) => part !== undefined && part !== false && part !== '').join(SEPARATOR)
}
