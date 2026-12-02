import { Slider, TimeSlider } from '@videojs/react'
import type { ReactElement } from 'react'

export function SeekPreview(): ReactElement {
  return (
    <TimeSlider.Preview className="bottom-full z-10 mb-2 grid justify-items-center gap-1 opacity-0 transition-opacity group-data-dragging/slider:opacity-100 group-data-pointing/slider:opacity-100">
      <Slider.Thumbnail.Root className="max-w-40 rounded-md border border-white/25 bg-black data-hidden:hidden @2xl:max-w-60">
        <Slider.Thumbnail.Image alt="" />
      </Slider.Thumbnail.Root>
      <TimeSlider.Value
        type="pointer"
        className="rounded-sm bg-black/75 px-1.5 py-0.5 text-xs tabular-nums"
      />
    </TimeSlider.Preview>
  )
}
