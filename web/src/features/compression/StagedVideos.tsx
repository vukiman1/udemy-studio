import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Columns2, GitMerge, Trash2 } from 'lucide-react'
import { useState, type ReactElement } from 'react'
import { discardStaged, mergeStaged } from '../../api/compression-queries'
import { QUERY_KEYS } from '../../api/queries'
import type { CompressionStagedVideo } from '../../api/types'
import { Button, ButtonSize, ButtonVariant } from '../../ui/Button'
import { CompareVideos } from './CompareVideos'
import { ConfirmedButton } from './ConfirmedButton'
import { ErrorText } from './ErrorText'
import { formatBytes } from './format'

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
        QUERY_KEYS.compressionMachines,
        QUERY_KEYS.compressionPlans,
        QUERY_KEYS.courseTools,
      ].map((queryKey) => queryClient.invalidateQueries({ queryKey })),
    )
  const merge = useMutation({ mutationFn: mergeStaged, onSettled: refresh })
  const discard = useMutation({ mutationFn: discardStaged, onSettled: refresh })
  const [comparedId, setComparedId] = useState<string>()
  const isPending = merge.isPending || discard.isPending
  const error = merge.error ?? discard.error
  const failures = [...(merge.data?.failures ?? []), ...(discard.data?.failures ?? [])]
  if (videos.length === 0 && failures.length === 0) return null

  const mergeable = videos.filter((video) => video.problem === undefined)
  const compared = mergeable.find((video) => video.id === comparedId)
  const bytesBefore = sum(mergeable, (video) => video.bytesBefore)
  const bytesAfter = sum(mergeable, (video) => video.bytesAfter)
  return (
    <div className="grid gap-2 rounded-lg bg-page p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p>
          <span className="font-semibold">Waiting to merge: {videos.length}</span>
          {mergeable.length > 0 && (
            <span className="text-muted tabular-nums">
              {' '}
              · {formatBytes(bytesBefore)} → {formatBytes(bytesAfter)}
            </span>
          )}
        </p>
        {mergeable.length > 0 && (
          <ConfirmedButton
            label="Merge all"
            icon={GitMerge}
            variant={ButtonVariant.Primary}
            question={`Replace ${originals(mergeable.length)}? This cannot be undone.`}
            confirmLabel="Merge"
            isPending={isPending}
            onConfirm={() => {
              discard.reset()
              merge.mutate(mergeable.map((video) => video.id))
            }}
          />
        )}
      </div>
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
      <ul className="grid max-h-72 gap-2 overflow-y-auto">
        {videos.map((video) => (
          <li key={video.id} className="grid gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-0 flex-1 wrap-anywhere">
                {video.lectureTitle}
                <span className="block text-xs text-muted tabular-nums">
                  {video.courseTitle !== undefined && `${video.courseTitle} · `}
                  {video.chapter} · {formatBytes(video.bytesBefore)} →{' '}
                  {formatBytes(video.bytesAfter)}
                </span>
              </span>
              {video.lectureId !== undefined && video.problem === undefined && (
                <Button
                  size={ButtonSize.Small}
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
              <ConfirmedButton
                label="Discard"
                icon={Trash2}
                variant={ButtonVariant.Ghost}
                question="Delete this encode and keep the original?"
                confirmLabel="Discard it"
                isPending={isPending}
                onConfirm={() => {
                  merge.reset()
                  discard.mutate([video.id])
                }}
              />
            </div>
            {video.problem !== undefined && (
              <ErrorText message={`Cannot merge: ${video.problem}`} />
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

function originals(count: number): string {
  return count === 1 ? '1 original' : `${String(count)} originals`
}

function sum<Item>(items: readonly Item[], valueOf: (item: Item) => number): number {
  return items.reduce((total, item) => total + valueOf(item), 0)
}
