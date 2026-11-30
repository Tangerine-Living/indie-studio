import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PreparedLocalPrompt } from '../domain/types'
import { confirmDialog, dialogState, settleDialog } from './dialogs'
import { createLocalPromptPreparation } from './localPromptPreparation'

const target = { baseUrl: 'https://text.example/v1', model: 'mock-text' }
const expiresAt = new Date(Date.now() + 60_000).toISOString()
function result(overrides: Partial<PreparedLocalPrompt> = {}): PreparedLocalPrompt {
  return {
    preparedId: 'prepared-1', originalPrompt: '戴着琉璃面具的钟表匠', originalNegative: '多余肢体',
    effectivePrompt: '戴着琉璃面具的钟表匠, pixel art', effectiveNegative: '多余肢体',
    prompt: '', negative: '', needsTranslation: true, source: 'dictionary', textTarget: target,
    expiresAt, ...overrides,
  }
}

const mocks = vi.hoisted(() => ({
  prepare: vi.fn(), translate: vi.fn(), cancel: vi.fn(),
}))
vi.mock('../platform', () => ({ platform: {
  kind: 'wails', prepareLocalPrompt: mocks.prepare,
  translatePreparedPrompt: mocks.translate, cancelPreparedPrompt: mocks.cancel,
} }))

beforeEach(() => {
  mocks.prepare.mockReset(); mocks.translate.mockReset(); mocks.cancel.mockReset()
  mocks.cancel.mockResolvedValue(undefined)
  settleDialog(false)
})
afterEach(() => { settleDialog(false); vi.restoreAllMocks() })

async function acceptConfirmations(count: number) {
  for (let i = 0; i < count; i++) {
    await vi.waitFor(() => expect(dialogState.open).toBe(true))
    settleDialog(true)
    await Promise.resolve()
  }
}

describe('local prompt preparation flow', () => {
  it('passes English locally, reuses an unexpired approval, and releases it after submission', async () => {
    mocks.prepare.mockResolvedValue(result({ originalPrompt: 'a barrel', originalNegative: '', effectivePrompt: 'a barrel', effectiveNegative: '', prompt: 'a barrel', negative: '', needsTranslation: false }))
    const flow = createLocalPromptPreparation()
    const input = { prompt: 'a barrel', negativePrompt: '' }
    const first = await flow.prepare(input, () => true)
    expect(first?.prompt).toBe('a barrel')
    expect(await flow.prepare(input, () => true)).toBe(first)
    expect(mocks.prepare).toHaveBeenCalledTimes(1)
    expect(mocks.translate).not.toHaveBeenCalled()
    expect(dialogState.open).toBe(false)
    flow.release()
    expect(mocks.cancel).toHaveBeenCalledWith('prepared-1')
  })

  it('suppresses duplicate clicks and cancels an in-flight translation', async () => {
    let finish!: (value: PreparedLocalPrompt) => void
    mocks.prepare.mockResolvedValue(result())
    mocks.translate.mockReturnValue(new Promise((resolve) => { finish = resolve }))
    const flow = createLocalPromptPreparation()
    const input = { prompt: '戴着琉璃面具的钟表匠', negativePrompt: '多余肢体' }
    const pending = flow.prepare(input, () => true)
    expect(await flow.prepare(input, () => true)).toBeNull()
    await acceptConfirmations(1)
    await vi.waitFor(() => expect(mocks.translate).toHaveBeenCalledTimes(1))
    flow.cancel()
    expect(mocks.cancel).toHaveBeenCalledWith('prepared-1')
    finish(result({ prompt: 'a clockmaker', negative: 'extra limbs', needsTranslation: false, source: 'api' }))
    expect(await pending).toBeNull()
    expect(dialogState.open).toBe(false)
  })

  it('rejects incomplete translations without replacing the original or retaining approval', async () => {
    mocks.prepare.mockResolvedValue(result())
    mocks.translate.mockResolvedValue(result({ prompt: 'a clockmaker', negative: '', needsTranslation: false, source: 'api' }))
    const flow = createLocalPromptPreparation()
    const pending = flow.prepare({ prompt: '戴着琉璃面具的钟表匠', negativePrompt: '多余肢体' }, () => true)
    const rejected = expect(pending).rejects.toThrow('提示词准备结果不完整')
    await acceptConfirmations(1)
    await rejected
    expect(mocks.cancel).toHaveBeenCalledWith('prepared-1')
    expect(dialogState.open).toBe(false)
  })

  it('leaves other dialogs intact and never overwrites their resolver', async () => {
    const other = confirmDialog({ title: 'Existing operation' })
    const resolver = dialogState.resolve
    mocks.prepare.mockResolvedValue(result())
    const flow = createLocalPromptPreparation()
    expect(await flow.prepare({ prompt: '戴着琉璃面具的钟表匠', negativePrompt: '' }, () => true)).toBeNull()
    flow.cancel()
    expect(dialogState.resolve).toBe(resolver)
    expect(dialogState.title).toBe('Existing operation')
    expect(mocks.translate).not.toHaveBeenCalled()
    settleDialog(true)
    expect(await other).toBe(true)
  })

  it('stops when the user rejects the translation comparison', async () => {
    mocks.prepare.mockResolvedValue(result())
    mocks.translate.mockResolvedValue(result({ prompt: 'a clockmaker', negative: 'extra limbs', needsTranslation: false, source: 'api' }))
    const flow = createLocalPromptPreparation()
    const pending = flow.prepare({ prompt: '戴着琉璃面具的钟表匠', negativePrompt: '多余肢体' }, () => true)
    await acceptConfirmations(1)
    await vi.waitFor(() => expect(dialogState.title).toBe('核对英文提示词'))
    expect(dialogState.detail).toContain('戴着琉璃面具的钟表匠')
    expect(dialogState.detail).toContain('a clockmaker')
    settleDialog(false)
    expect(await pending).toBeNull()
    expect(mocks.cancel).toHaveBeenCalledWith('prepared-1')
  })

  it('confirms text transmission and reviewed translation before returning prepared text', async () => {
    mocks.prepare.mockResolvedValue(result())
    mocks.translate.mockResolvedValue(result({
      prompt: 'a clockmaker wearing a glass mask, pixel art', negative: 'extra limbs',
      needsTranslation: false, source: 'api',
    }))
    const flow = createLocalPromptPreparation()
    const pending = flow.prepare({ prompt: '戴着琉璃面具的钟表匠', negativePrompt: '多余肢体' }, () => true)
    await acceptConfirmations(1)
    await vi.waitFor(() => expect(mocks.translate).toHaveBeenCalledWith('prepared-1'))
    await acceptConfirmations(1)
    const prepared = await pending
    expect(prepared?.prompt).toContain('clockmaker')
    expect(mocks.prepare).toHaveBeenCalledWith({ prompt: '戴着琉璃面具的钟表匠', negativePrompt: '多余肢体' })
    expect(mocks.cancel).not.toHaveBeenCalled()
    flow.release()
  })

  it('does not call the text model or return a prompt after send consent is declined', async () => {
    mocks.prepare.mockResolvedValue(result())
    const flow = createLocalPromptPreparation()
    const pending = flow.prepare({ prompt: '戴着琉璃面具的钟表匠', negativePrompt: '' }, () => true)
    await vi.waitFor(() => expect(dialogState.open).toBe(true))
    settleDialog(false)
    expect(await pending).toBeNull()
    expect(mocks.translate).not.toHaveBeenCalled()
    expect(mocks.cancel).toHaveBeenCalledWith('prepared-1')
  })

  it('ignores late translation results after the caller snapshot becomes stale', async () => {
    let current = true
    let resolveTranslation!: (value: PreparedLocalPrompt) => void
    mocks.prepare.mockResolvedValue(result())
    mocks.translate.mockReturnValue(new Promise((resolve) => { resolveTranslation = resolve }))
    const flow = createLocalPromptPreparation()
    const pending = flow.prepare({ prompt: '戴着琉璃面具的钟表匠', negativePrompt: '' }, () => current)
    await acceptConfirmations(1)
    await vi.waitFor(() => expect(mocks.translate).toHaveBeenCalled())
    current = false
    resolveTranslation(result({ prompt: 'a clockmaker', negative: '', needsTranslation: false, source: 'api' }))
    expect(await pending).toBeNull()
    expect(mocks.cancel).toHaveBeenCalledWith('prepared-1')
  })
})
