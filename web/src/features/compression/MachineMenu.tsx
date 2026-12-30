import { Ellipsis, KeyRound, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type ReactElement } from 'react'
import { IconButton } from '../../ui/IconButton'

interface MachineMenuProps {
  readonly onNewCommand: () => void
  readonly onRemove: () => void
}

const ITEM =
  'flex min-h-10 w-full items-center gap-2.5 rounded-lg bg-transparent px-3 text-left text-[13px] hover:bg-ink/7 [&_svg]:size-4'

export function MachineMenu({ onNewCommand, onRemove }: MachineMenuProps): ReactElement {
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
  const choose = (action: () => void) => () => {
    setIsOpen(false)
    action()
  }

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
        label="More"
        aria-expanded={isOpen}
        onClick={() => {
          setIsOpen(!isOpen)
        }}
      />
      {isOpen && (
        <div className="absolute top-full right-0 z-10 mt-1 w-48 rounded-xl bg-button p-1.5 shadow-[0_16px_40px_rgba(0,0,0,0.35)]">
          <button type="button" className={ITEM} onClick={choose(onNewCommand)}>
            <KeyRound aria-hidden="true" />
            New command
          </button>
          <button type="button" className={`${ITEM} text-danger`} onClick={choose(onRemove)}>
            <Trash2 aria-hidden="true" />
            Remove
          </button>
        </div>
      )}
    </div>
  )
}
