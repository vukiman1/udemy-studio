import { fireEvent, render, screen } from '@testing-library/react'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import { Dialog } from './Dialog'

const OUTSIDE = { clientX: 500, clientY: 500 }

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function showModal(): void {
    this.open = true
  }
})

function renderDialog(): { onClose: () => void; dialog: HTMLElement } {
  const onClose = vi.fn()
  render(
    <Dialog label="Test" onClose={onClose}>
      <p>Content</p>
    </Dialog>,
  )
  return { onClose, dialog: screen.getByRole('dialog') }
}

describe('Dialog', () => {
  it('closes on a click outside it', () => {
    const { onClose, dialog } = renderDialog()
    fireEvent.mouseDown(dialog, OUTSIDE)
    fireEvent.click(dialog, OUTSIDE)
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('stays open on a click inside, or a press that starts inside and ends outside', () => {
    const { onClose, dialog } = renderDialog()
    const content = screen.getByText('Content')
    fireEvent.mouseDown(content)
    fireEvent.click(content)
    fireEvent.mouseDown(content)
    fireEvent.click(dialog, OUTSIDE)
    expect(onClose).not.toHaveBeenCalled()
  })
})
