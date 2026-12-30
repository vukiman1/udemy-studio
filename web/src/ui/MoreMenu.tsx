import { Ellipsis, type LucideIcon } from 'lucide-react'
import { useEffect, useRef, useState, type ReactElement } from 'react'
import { IconButton } from './IconButton'

export interface MenuItem {
  readonly label: string
  readonly icon: LucideIcon
  readonly isDanger?: boolean
  readonly onChoose: () => void
}

interface MoreMenuProps {
  readonly label?: string
  readonly items: readonly MenuItem[]
}

const ITEM =
  'flex min-h-10 w-full items-center gap-2.5 rounded-lg bg-transparent px-3 text-left text-[13px] hover:bg-ink/7 [&_svg]:size-4'

export function MoreMenu({ label = 'More', items }: MoreMenuProps): ReactElement {
  const [isOpen, setIsOpen] = useState(false)
  const container = useRef<HTMLDivElement | null>(null)
  useEffect(() => {
    if (!isOpen) return undefined
    const closeOutside = (event: PointerEvent): void => {
      if (event.target instanceof Node && container.current?.contains(event.target) !== true)
        setIsOpen(false)
    }
    document.addEventListener('pointerdown', closeOutside)
    return () => {
      document.removeEventListener('pointerdown', closeOutside)
    }
  }, [isOpen])

  return (
    <div
      ref={container}
      className="relative"
      onKeyDown={(event) => {
        if (event.key !== 'Escape' || !isOpen) return
        // Escape closes the menu alone, not the dialog around it.
        event.preventDefault()
        setIsOpen(false)
      }}
    >
      <IconButton
        icon={Ellipsis}
        label={label}
        aria-expanded={isOpen}
        onClick={() => {
          setIsOpen(!isOpen)
        }}
      />
      {isOpen && (
        <div className="absolute top-full right-0 z-10 mt-1 w-48 rounded-xl bg-button p-1.5 shadow-[0_16px_40px_rgba(0,0,0,0.35)]">
          {items.map(({ label: itemLabel, icon: Icon, isDanger = false, onChoose }) => (
            <button
              key={itemLabel}
              type="button"
              className={`${ITEM} ${isDanger ? 'text-danger' : ''}`}
              onClick={() => {
                setIsOpen(false)
                onChoose()
              }}
            >
              <Icon aria-hidden="true" />
              {itemLabel}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
