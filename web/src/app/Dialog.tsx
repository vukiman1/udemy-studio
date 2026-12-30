import { X } from 'lucide-react'
import { useEffect, useRef, type MouseEvent, type ReactElement, type ReactNode } from 'react'
import { IconButton } from '../ui/IconButton'
import { useSmoothHeight } from './use-smooth-height'

export enum DialogWidth {
  Narrow = 'narrow',
  Wide = 'wide',
}

const WIDTH_CLASSES: Readonly<Record<DialogWidth, string>> = {
  [DialogWidth.Narrow]: 'w-[min(720px,94vw)]',
  [DialogWidth.Wide]: 'w-[min(960px,94vw)]',
}

interface DialogProps {
  readonly label: string
  readonly width?: DialogWidth
  readonly onClose: () => void
  readonly children: ReactNode
}

export function Dialog({
  label,
  width = DialogWidth.Narrow,
  onClose,
  children,
}: DialogProps): ReactElement {
  const dialogRef = useRef<HTMLDialogElement | null>(null)
  const contentRef = useRef<HTMLDivElement | null>(null)
  useSmoothHeight(dialogRef, contentRef)
  useEffect(() => {
    dialogRef.current?.showModal()
  }, [])
  // A press that starts inside, as when selecting text, does not close the dialog wherever it ends.
  const pressedOutside = useRef(false)

  return (
    <dialog
      ref={dialogRef}
      onClose={onClose}
      onMouseDown={(event) => {
        pressedOutside.current = isOutside(event)
      }}
      onClick={(event) => {
        if (pressedOutside.current && isOutside(event)) onClose()
        pressedOutside.current = false
      }}
      aria-label={label}
      className={`m-auto ${WIDTH_CLASSES[width]} overflow-x-hidden overflow-y-auto rounded-[20px] bg-card p-0 text-ink shadow-[0_30px_106px_rgba(0,0,0,0.6)] backdrop:bg-black/50 motion-safe:animate-dialog-in motion-safe:backdrop:animate-fade-in max-md:mb-0 max-md:w-full max-md:max-w-none max-md:rounded-b-none max-md:motion-safe:animate-sheet-up`}
    >
      <div ref={contentRef}>{children}</div>
    </dialog>
  )
}

// The backdrop belongs to the dialog element, and so does its scrollbar; only the position tells them apart.
function isOutside(event: MouseEvent<HTMLDialogElement>): boolean {
  if (event.target !== event.currentTarget) return false
  const { left, right, top, bottom } = event.currentTarget.getBoundingClientRect()
  return (
    event.clientX < left || event.clientX > right || event.clientY < top || event.clientY > bottom
  )
}

interface DialogHeaderProps {
  readonly title: string
  readonly detail: ReactNode
  readonly start?: ReactNode
  readonly actions?: ReactNode
  readonly onClose: () => void
}

export function DialogHeader({
  title,
  detail,
  start,
  actions,
  onClose,
}: DialogHeaderProps): ReactElement {
  return (
    <header
      className={`flex items-center gap-2 pt-4 pr-4 pb-1 ${start === undefined ? 'pl-6' : 'pl-4'}`}
    >
      {start}
      <div className="grid min-w-0 flex-1 gap-1">
        <h2 className="text-lg leading-snug font-bold wrap-anywhere">{title}</h2>
        <div className="text-[13px] text-muted">{detail}</div>
      </div>
      {actions}
      <IconButton icon={X} label="Close" onClick={onClose} />
    </header>
  )
}

interface DialogPartProps {
  readonly children: ReactNode
}

export function DialogBody({ children }: DialogPartProps): ReactElement {
  return <div className="grid gap-4 px-6 py-5 text-sm motion-safe:animate-fade-in">{children}</div>
}

export function DialogFooter({ children }: DialogPartProps): ReactElement {
  return (
    <div className="flex flex-wrap items-center justify-end gap-2.5 border-t border-line bg-page px-6 py-4">
      {children}
    </div>
  )
}
