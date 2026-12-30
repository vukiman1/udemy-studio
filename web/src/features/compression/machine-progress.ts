import type { CompressionMachine, CompressionMachineVideo } from '../../api/types'

const PERCENT = 100

export function activeVideo({ videos }: CompressionMachine): CompressionMachineVideo | undefined {
  return videos.find((video) => video.state !== 'waiting') ?? videos[0]
}

export function videoStatus({
  state,
  encodedSeconds,
  lengthSeconds,
}: CompressionMachineVideo): string {
  if (state !== 'encoding' || lengthSeconds === 0) return state
  return `${String(Math.min(PERCENT, Math.round((encodedSeconds / lengthSeconds) * PERCENT)))}%`
}
