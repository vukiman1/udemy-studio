import { describe, expect, it } from 'vitest'
import type { ArchiveRun, CourseTools, PublishRun, TranslationRun } from '../../api/types'
import {
  ToolState,
  archiveStatus,
  compressionStatus,
  publishStatus,
  translationStatus,
} from './tool-state'

function translationRun(state: TranslationRun['state'], failed = 0): TranslationRun {
  return {
    state,
    total: 10,
    finished: 4,
    costUsd: 0,
    failed: Array.from({ length: failed }, (_, position) => ({
      path: `p${String(position)}`,
      lectureTitle: 'L',
      reason: 'r',
    })),
  }
}

type Translation = CourseTools['translation']

describe('translationStatus', () => {
  it('reports progress while a run is going', () => {
    const status = translationStatus({ lectures: 10, pending: 6, run: translationRun('running') })
    expect(status.state).toBe(ToolState.Running)
    expect(status.progress).toBeCloseTo(0.4)
    expect(status.label).toBe('Translating 4/10')
  })

  it('is done once every lecture has Vietnamese subtitles, whatever the last run did', () => {
    expect(
      translationStatus({ lectures: 10, pending: 0, run: translationRun('done', 2) }).state,
    ).toBe(ToolState.Done)
  })

  it('opens again when lectures without Vietnamese subtitles are added after a finished run', () => {
    const afterNewDownload: Translation = { lectures: 12, pending: 2, run: translationRun('done') }
    expect(translationStatus(afterNewDownload).state).toBe(ToolState.Idle)
  })

  it('shows a failure while lectures are left after a run that had errors', () => {
    expect(
      translationStatus({ lectures: 10, pending: 3, run: translationRun('done', 3) }).state,
    ).toBe(ToolState.Failed)
  })
})

describe('compressionStatus', () => {
  it('waits for the survey before calling a course done', () => {
    expect(compressionStatus({ videos: 5, pending: 0, unchecked: 2, staged: 0 }).state).toBe(
      ToolState.Checking,
    )
    expect(compressionStatus({ videos: 5, pending: 0, unchecked: 0, staged: 0 }).state).toBe(
      ToolState.Done,
    )
  })

  it('stays open while compressed videos wait to be merged', () => {
    const status = compressionStatus({ videos: 5, pending: 0, unchecked: 0, staged: 3 })
    expect(status.state).toBe(ToolState.Idle)
    expect(status.label).toBe('Merge 3')
  })

  it('is unavailable without ffmpeg', () => {
    expect(compressionStatus(undefined).state).toBe(ToolState.Unavailable)
  })
})

function publishRun(state: PublishRun['state']): PublishRun {
  return {
    courseId: 'course',
    title: 'Course',
    state,
    totalFiles: 40,
    sentFiles: 10,
    skippedFiles: 10,
    totalBytes: 1000,
    sentBytes: 250,
  }
}

describe('publishStatus', () => {
  it('follows the bytes sent while a publish runs', () => {
    const status = publishStatus(publishRun('running'), false)
    expect(status.state).toBe(ToolState.Running)
    expect(status.progress).toBeCloseTo(0.25)
    expect(status.label).toBe('Publishing 25%')
  })

  it('stays open on a published course so changed files can be sent again', () => {
    const status = publishStatus(publishRun('done'), true)
    expect(status.state).toBe(ToolState.Idle)
    expect(status.label).toBe('Update R2')
  })

  it('shows a failed publish until it is retried', () => {
    expect(publishStatus(publishRun('failed'), false).state).toBe(ToolState.Failed)
  })
})

describe('archiveStatus', () => {
  const run: ArchiveRun = {
    courseId: 'course',
    direction: 'upload',
    finishedChapters: 0,
    state: 'running',
    totalFiles: 40,
    sentFiles: 10,
    skippedFiles: 10,
    totalBytes: 1000,
    sentBytes: 420,
  }
  const archived = {
    courseId: 'course',
    title: 'Course',
    sizeBytes: 1_000,
    archivedChapters: 15,
    totalChapters: 23,
    awayChapters: 0,
    changed: true,
    isHere: true,
  }

  it('tells a waiting course from one being sent', () => {
    expect(archiveStatus(run, undefined).label).toBe('Drive 42%')
    expect(archiveStatus({ ...run, state: 'queued', sentBytes: 0 }, undefined).label).toBe('Queued')
    expect(archiveStatus({ ...run, direction: 'download' }, undefined).detail).toBe(
      'Downloading 20/40 files',
    )
  })

  it('asks for an update once an archived chapter changed, and stays red after a failure', () => {
    expect(archiveStatus(undefined, archived).label).toBe('Update Drive')
    expect(archiveStatus(undefined, { ...archived, changed: false }).label).toBe('Drive')
    expect(archiveStatus({ ...run, state: 'failed' }, archived).state).toBe(ToolState.Failed)
  })
})
