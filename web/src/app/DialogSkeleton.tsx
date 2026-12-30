import type { ReactElement } from 'react'

const NAME_WIDTHS = ['w-2/5', 'w-3/5', 'w-1/3', 'w-1/2', 'w-2/3', 'w-2/5'] as const

interface DialogSkeletonProps {
  readonly label: string
  readonly tiles?: number
  readonly hasChapters?: boolean
  readonly machines?: number
}

// DialogSkeleton stands where the tiles, chapters or machines of a dialog will be, so little moves once they arrive.
export function DialogSkeleton({
  label,
  tiles = 0,
  hasChapters = false,
  machines = 0,
}: DialogSkeletonProps): ReactElement {
  return (
    <div className="skeleton-reveal grid gap-4" role="status" aria-label={label}>
      {tiles > 0 && (
        <div className="flex flex-wrap gap-3">
          {Array.from({ length: tiles }, (_, position) => (
            <div
              key={position}
              className="grid h-[76px] flex-1 basis-32 content-center gap-2.5 rounded-xl bg-page px-4"
            >
              <span className="skeleton h-2.5 w-14" />
              <span className="skeleton h-4 w-20" />
            </div>
          ))}
        </div>
      )}
      {machines > 0 && (
        <div className="grid gap-2.5">
          {Array.from({ length: machines }, (_, position) => (
            <div
              key={position}
              className="flex h-[52px] items-center justify-between gap-3 rounded-2xl bg-surface-raised px-4"
            >
              <span className="skeleton h-3.5 w-28" />
              <span className="skeleton h-3 w-16" />
            </div>
          ))}
        </div>
      )}
      {hasChapters && (
        <div className="grid gap-3.5">
          <span className="skeleton h-3 w-16" />
          <div className="grid gap-1 rounded-xl bg-page p-1.5">
            {NAME_WIDTHS.map((width, position) => (
              <div key={position} className="flex h-[36px] items-center gap-3 px-2.5">
                <span className="skeleton size-4 shrink-0" />
                <span className="min-w-0 flex-1">
                  <span className={`skeleton block h-3 ${width}`} />
                </span>
                <span className="skeleton h-2.5 w-12 shrink-0" />
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
