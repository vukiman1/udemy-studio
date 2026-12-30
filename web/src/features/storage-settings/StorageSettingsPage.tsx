import type { ReactElement } from 'react'
import { useIsLibraryCopy } from '../../api/server-queries'
import { useStorageSettings, useStorageUsage } from '../../api/storage-queries'
import type { StorageSettings } from '../../api/types'
import { PageStatus } from '../../app/PageStatus'
import { StorageUsageMeter } from '../../app/StorageUsageMeter'
import { SettingsCard } from '../../ui/SettingsCard'
import { SETTINGS_LABEL, SETTINGS_ROW } from '../../ui/settings-row'
import { TEXT_FIELD } from '../../ui/text-field'
import { GoogleDriveCard } from './GoogleDriveCard'
import { RemovePublishedButton } from './RemovePublishedButton'
import { StorageCheckField } from './StorageCheckField'
import { StorageFooter } from './StorageFooter'
import { StorageKeysField } from './StorageKeysField'
import { useStorageDraft } from './use-storage-draft'

const URL_PLACEHOLDER = 'https://<account-id>.r2.cloudflarestorage.com/<bucket>'

export function StorageSettingsPage(): ReactElement {
  const settings = useStorageSettings()
  const isLibraryCopy = useIsLibraryCopy()

  return (
    <main className="grid max-w-[1160px] content-start gap-7 px-5 py-8 md:px-10 md:py-10">
      <h1 className="text-[30px] font-semibold">Cloud storage</h1>
      {settings.isError && <PageStatus tone="error" message={settings.error.message} />}
      {settings.data !== undefined && (
        <StorageEditor key={settingsVersion(settings.data)} saved={settings.data} />
      )}
      {isLibraryCopy && <GoogleDriveCard />}
    </main>
  )
}

interface StorageEditorProps {
  readonly saved: StorageSettings
}

function StorageEditor({ saved }: StorageEditorProps): ReactElement {
  const editor = useStorageDraft(saved)
  return (
    <SettingsCard title="Connection">
      <label className={SETTINGS_ROW}>
        <span className={SETTINGS_LABEL}>S3 API URL</span>
        <input
          className={`${TEXT_FIELD} font-mono`}
          type="url"
          autoComplete="off"
          spellCheck={false}
          placeholder={URL_PLACEHOLDER}
          value={editor.draft.url}
          onChange={(event) => {
            editor.typeUrl(event.target.value)
          }}
        />
      </label>
      <StorageKeysField editor={editor} />
      <StorageCheckField editor={editor} />
      {saved.configured && <UsageField />}
      <StorageFooter editor={editor} />
    </SettingsCard>
  )
}

function UsageField(): ReactElement | null {
  const usage = useStorageUsage(true)
  const isLibraryCopy = useIsLibraryCopy()
  if (usage.data == null) return null
  return (
    <div className={SETTINGS_ROW}>
      <span className={SETTINGS_LABEL}>Usage</span>
      <StorageUsageMeter {...usage.data} />
      {isLibraryCopy && usage.data.usedBytes > 0 && <RemovePublishedButton />}
    </div>
  )
}

function settingsVersion(settings: StorageSettings): string {
  return [String(settings.configured), settings.url, settings.accessKeyIdHint].join('|')
}
