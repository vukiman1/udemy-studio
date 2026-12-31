import type { CompressionMachine, CompressionMachineVideo } from '../../api/types'

export function activeVideos({ videos }: CompressionMachine): readonly CompressionMachineVideo[] {
  const active = videos.filter((video) => video.state !== 'waiting')
  return active.length > 0 ? active : videos.slice(0, 1)
}

export function activeVideo(machine: CompressionMachine): CompressionMachineVideo | undefined {
  return activeVideos(machine)[0]
}
