import { afterEach, describe, expect, it } from 'vitest'
import { confirmDialog, createConfirmationController, dialogState, promptDialog, settleDialog } from './dialogs'

afterEach(() => settleDialog(false))

describe('confirmation ownership', () => {
  it('cancels only its own pending confirmation', async () => {
    const controller = createConfirmationController()
    const pending = controller.confirm({ title: 'Generate' })
    expect(dialogState.title).toBe('Generate')
    controller.cancel()
    expect(await pending).toBe(false)
    expect(dialogState.open).toBe(false)
  })

  it('does not close or overwrite another operation', async () => {
    const controller = createConfirmationController()
    const other = confirmDialog({ title: 'Other operation' })
    const resolver = dialogState.resolve
    expect(await controller.confirm({ title: 'Generate' })).toBe(false)
    expect(await promptDialog({ title: 'New name' })).toBeNull()
    controller.cancel()
    expect(dialogState.resolve).toBe(resolver)
    expect(dialogState.title).toBe('Other operation')
    settleDialog(true)
    expect(await other).toBe(true)
  })

  it('does not cancel a subsequent unrelated dialog after its own has finished', async () => {
    const controller = createConfirmationController()
    const pending = controller.confirm({ title: 'Generate' })
    settleDialog(true)
    expect(await pending).toBe(true)
    const other = confirmDialog({ title: 'Keep this open' })
    controller.cancel()
    expect(dialogState.open).toBe(true)
    expect(dialogState.title).toBe('Keep this open')
    settleDialog(false)
    expect(await other).toBe(false)
  })
})
