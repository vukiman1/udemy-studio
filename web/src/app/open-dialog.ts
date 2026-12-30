import { useSearchParams } from 'react-router'

const DIALOG_PARAM = 'dialog'
const ID_PARAM = 'id'
const VIEW_PARAM = 'view'

export enum DialogName {
  Translate = 'translate',
  Compress = 'compress',
  Publish = 'publish',
  Drive = 'drive',
  Download = 'download',
  Job = 'job',
  RestoreBackup = 'restore-backup',
}

interface OpenDialog {
  readonly name: string | undefined
  // id says what the dialog is about, such as a course.
  readonly id: string | undefined
  readonly open: (name: DialogName, id?: string) => void
  readonly close: () => void
}

// useOpenDialog keeps the open dialog in the address, so reloading the page opens it again.
export function useOpenDialog(): OpenDialog {
  const [params, setParams] = useSearchParams()
  const show = (name?: DialogName, id?: string): void => {
    const next = new URLSearchParams(params)
    for (const param of [DIALOG_PARAM, ID_PARAM, VIEW_PARAM]) next.delete(param)
    if (name !== undefined) next.set(DIALOG_PARAM, name)
    if (id !== undefined) next.set(ID_PARAM, id)
    setParams(next, { replace: true, preventScrollReset: true })
  }
  return {
    name: params.get(DIALOG_PARAM) ?? undefined,
    id: params.get(ID_PARAM) ?? undefined,
    open: show,
    close: () => {
      show()
    },
  }
}

// useDialogView keeps which part of the open dialog is shown in the address too.
// The address is no place for secrets: it ends up in the browser's history and in server logs.
export function useDialogView(): readonly [string | undefined, (view: string | undefined) => void] {
  const [params, setParams] = useSearchParams()
  return [
    params.get(VIEW_PARAM) ?? undefined,
    (view) => {
      const next = new URLSearchParams(params)
      if (view === undefined) next.delete(VIEW_PARAM)
      else next.set(VIEW_PARAM, view)
      setParams(next, { replace: true, preventScrollReset: true })
    },
  ]
}
