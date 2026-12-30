import type { CompressionMachine, CompressionMachineVideo } from '../../api/types'

export function activeVideo({ videos }: CompressionMachine): CompressionMachineVideo | undefined {
  return videos.find((video) => video.state !== 'waiting') ?? videos[0]
}
