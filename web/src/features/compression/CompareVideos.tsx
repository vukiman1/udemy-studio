import { useRef, useState, type ReactElement } from 'react'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'

interface CompareVideosProps {
  readonly lectureId: string
  readonly stagedId: string
}

// CompareVideos switches one player between the original and the encode at the same moment, which shows a difference
// better than two small pictures side by side.
export function CompareVideos({ lectureId, stagedId }: CompareVideosProps): ReactElement {
  const player = useRef<HTMLVideoElement | null>(null)
  const resume = useRef({ at: 0, isPlaying: false })
  const [isCompressed, setIsCompressed] = useState(true)
  const [hasFailed, setHasFailed] = useState(false)
  const show = (next: boolean): void => {
    if (next === isCompressed) return
    const { current } = player
    if (current !== null && current.readyState > 0)
      resume.current = { at: current.currentTime, isPlaying: !current.paused }
    setHasFailed(false)
    setIsCompressed(next)
  }

  return (
    <div className="grid gap-2">
      <div className="flex gap-2" role="group" aria-label="Version shown">
        {[true, false].map((version) => (
          <Button
            key={String(version)}
            size={ButtonSize.Small}
            variant={version === isCompressed ? ButtonVariant.Primary : ButtonVariant.Secondary}
            aria-pressed={version === isCompressed}
            onClick={() => {
              show(version)
            }}
          >
            {version ? 'Compressed' : 'Original'}
          </Button>
        ))}
      </div>
      <video
        ref={player}
        className="aspect-video w-full rounded-lg bg-black"
        controls
        preload="metadata"
        aria-label={isCompressed ? 'Compressed video' : 'Original video'}
        src={
          isCompressed
            ? `/api/compression/staged/${encodeURIComponent(stagedId)}/video`
            : `/media/${encodeURIComponent(lectureId)}`
        }
        onLoadedMetadata={(event) => {
          const video = event.currentTarget
          video.currentTime = resume.current.at
          if (resume.current.isPlaying) void video.play()
        }}
        onError={() => {
          setHasFailed(true)
        }}
      />
      {hasFailed && (
        <p className="text-xs text-danger" role="alert">
          This browser cannot play this version.
        </p>
      )}
    </div>
  )
}
