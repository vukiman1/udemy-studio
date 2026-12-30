import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, Columns2, Trash2 } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { discardStaged, mergeStaged } from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionStagedVideo } from '../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { IconButton } from '../../ui/IconButton'
import { CompareVideos } from './CompareVideos'
import { ConfirmBox } from '../../ui/ConfirmBox'
import { ErrorText } from './ErrorText'
import { formatBytes } from './format'

const PERCENT = 100
const MERGE_ALL = 'merge-all'

interface StagedVideosProps {
  readonly videos: readonly CompressionStagedVideo[]
}

// StagedVideos are encodes that replace their originals only once merged.
export function StagedVideos({ videos }: StagedVideosProps): ReactElement | null {
  const queryClient = useQueryClient()
  const refresh = (): Promise<unknown> =>
    Promise.all(
      [
        QUERY_KEYS.compressionStaged,
        QUERY_KEYS.compressionEvents,
        QUERY_KEYS.compressionMachines,
        QUERY_KEYS.compressionPlans,
        QUERY_KEYS.courseTools,
      ].map((queryKey) => queryClient.invalidateQueries({ queryKey })),
    )
  const merge = useMutation({ mutationFn: mergeStaged, onSettled: refresh })
  const discard = useMutation({ mutationFn: discardStaged, onSettled: refresh })
  const [comparedId, setComparedId] = useState<string>()
  // What is being asked about: merging all, or the id of the video to discard.
  const [asked, setAsked] = useState<string>()
  const isPending = merge.isPending || discard.isPending
  const error = merge.error ?? discard.error
  const failures = [...(merge.data?.failures ?? []), ...(discard.data?.failures ?? [])]
  if (videos.length === 0 && failures.length === 0) return null

  const mergeable = videos.filter((video) => video.problem === undefined)
  const compared = mergeable.find((video) => video.id === comparedId)
  const hasSeveralCourses = new Set(videos.map((video) => video.courseTitle)).size > 1
  const stopAsking = (): void => {
    setAsked(undefined)
  }
  return (
    <section className="grid gap-3" aria-label="Ready to merge">
      {mergeable.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="grid gap-0.5">
            <h3 className="text-[15px] font-semibold">
              {countOf(mergeable.length, 'video')} ready to merge
            </h3>
            <p className="text-[13px] text-muted tabular-nums">
              {formatBytes(sum(mergeable, (video) => video.bytesBefore))} →{' '}
              {formatBytes(sum(mergeable, (video) => video.bytesAfter))}
            </p>
          </div>
          {asked !== MERGE_ALL && (
            <Button
              variant={ButtonVariant.Primary}
              icon={Check}
              isLoading={merge.isPending}
              disabled={isPending}
              onClick={() => {
                setAsked(MERGE_ALL)
              }}
            >
              Merge all
            </Button>
          )}
        </div>
      )}
      {asked === MERGE_ALL && mergeable.length > 0 && (
        <ConfirmBox
          question={`Replace ${countOf(mergeable.length, 'original')}? This cannot be undone.`}
          confirmLabel="Replace"
          onCancel={stopAsking}
          onConfirm={() => {
            stopAsking()
            discard.reset()
            merge.mutate(mergeable.map((video) => video.id))
          }}
        />
      )}
      {error !== null && <ErrorText message={error.message} />}
      {failures.length > 0 && (
        <ErrorText
          message={`${String(failures.length)} left as they were: ${[...new Set(failures.map((failure) => failure.reason))].join('; ')}`}
        />
      )}
      {compared?.lectureId !== undefined && (
        <div className="grid gap-2">
          <p className="font-semibold wrap-anywhere">{compared.lectureTitle}</p>
          <CompareVideos key={compared.id} lectureId={compared.lectureId} stagedId={compared.id} />
        </div>
      )}
      <ul className="max-h-80 divide-y divide-line overflow-y-auto border-y border-line">
        {videos.map((video) => (
          <li key={video.id} className="grid gap-2 py-2">
            <div className="flex items-center gap-1">
              <span className="min-w-0 flex-1 wrap-anywhere">
                <span className="font-semibold">{video.lectureTitle}</span>
                <span className="block text-[13px] text-muted tabular-nums">
                  {hasSeveralCourses &&
                    video.courseTitle !== undefined &&
                    `${video.courseTitle} · `}
                  {formatBytes(video.bytesBefore)} → {formatBytes(video.bytesAfter)} ·{' '}
                  {Math.round(PERCENT * (1 - video.bytesAfter / video.bytesBefore))}% smaller
                </span>
              </span>
              {video.lectureId !== undefined && video.problem === undefined && (
                <Button
                  size={ButtonSize.Large}
                  variant={ButtonVariant.Ghost}
                  icon={Columns2}
                  aria-expanded={comparedId === video.id}
                  onClick={() => {
                    setComparedId(comparedId === video.id ? undefined : video.id)
                  }}
                >
                  Compare
                </Button>
              )}
              <IconButton
                icon={Trash2}
                label={`Discard ${video.lectureTitle}`}
                disabled={isPending}
                onClick={() => {
                  setAsked(video.id)
                }}
              />
            </div>
            {video.problem !== undefined && (
              <ErrorText message={`Cannot merge: ${video.problem}`} />
            )}
            {asked === video.id && (
              <ConfirmBox
                question="Delete this encode and keep the original?"
                confirmLabel="Discard"
                onCancel={stopAsking}
                onConfirm={() => {
                  stopAsking()
                  merge.reset()
                  discard.mutate([video.id])
                }}
              />
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

function countOf(count: number, noun: string): string {
  return `${String(count)} ${noun}${count === 1 ? '' : 's'}`
}

function sum<Item>(items: readonly Item[], valueOf: (item: Item) => number): number {
  return items.reduce((total, item) => total + valueOf(item), 0)
}
