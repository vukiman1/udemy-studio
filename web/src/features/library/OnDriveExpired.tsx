import { LogIn } from 'lucide-react'
import type { ReactElement } from 'react'
import { STORAGE_SETTINGS_PATH } from '../../app/paths'
import { Button } from '../../ui/Button'

const HEADING_ID = 'on-drive-heading'

export function OnDriveExpired(): ReactElement {
  return (
    <section className="grid justify-items-start gap-4" aria-labelledby={HEADING_ID}>
      <h2 id={HEADING_ID} className="m-0 text-xl font-semibold">
        On Drive
      </h2>
      <Button to={STORAGE_SETTINGS_PATH} icon={LogIn}>
        Sign in again
      </Button>
    </section>
  )
}
