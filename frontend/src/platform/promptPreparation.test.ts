import { afterEach, describe, expect, it, vi } from 'vitest'
import { createWailsPlatform } from './wails'
import { parsePreparedLocalPrompt } from '../domain/schema'

const prepared = {
  preparedId: 'one-use-id', originalPrompt: '木桶', originalNegative: '模糊',
  effectivePrompt: '木桶, pixel art', effectiveNegative: '模糊',
  prompt: 'barrel, pixel art', negative: 'blurry', needsTranslation: false,
  source: 'dictionary', textTarget: { baseUrl: 'https://text.example/v1', model: 'text-model' },
  expiresAt: new Date(Date.now() + 60_000).toISOString(),
}
function bindings(extra: Record<string, unknown>) {
  Object.defineProperty(window, 'go', { configurable: true, value: { main: { App: extra } } })
}
afterEach(() => { Reflect.deleteProperty(window, 'go') })

describe('desktop prepared-prompt contract', () => {
  it('passes only the explicit text input and ID to each translation bridge method', async () => {
    const prepare = vi.fn().mockResolvedValue(prepared)
    const translate = vi.fn().mockResolvedValue({ ...prepared, source: 'api' })
    const cancel = vi.fn().mockResolvedValue(undefined)
    bindings({ PrepareLocalPrompt: prepare, TranslatePreparedPrompt: translate, CancelPreparedPrompt: cancel })
    const platform = createWailsPlatform()
    const input = { prompt: '木桶', negativePrompt: '模糊', mode: 'inpaint' as const }
    expect(await platform.prepareLocalPrompt(input)).toEqual(prepared)
    expect(prepare).toHaveBeenCalledWith(input)
    expect((await platform.translatePreparedPrompt(prepared.preparedId)).source).toBe('api')
    expect(translate).toHaveBeenCalledWith('one-use-id')
    await platform.cancelPreparedPrompt('one-use-id')
    expect(cancel).toHaveBeenCalledWith('one-use-id')
  })

  it.each([
    { source: 'partial' }, { source: 'unknown' }, { prompt: '' },
    { prompt: '戴面具 clockmaker' }, { negative: '' }, { expiresAt: 'invalid' },
  ])('rejects an invalid prepared response: %j', (patch) => {
    expect(() => parsePreparedLocalPrompt({ ...prepared, ...patch })).toThrow()
  })

  it('accepts a needs-translation record but never labels it complete', () => {
    expect(parsePreparedLocalPrompt({ ...prepared, needsTranslation: true, prompt: '', negative: '' }).needsTranslation).toBe(true)
  })

  it('rejects legacy partial translation instead of silently marking it dictionary', async () => {
    bindings({ TranslatePrompt: vi.fn().mockResolvedValue({ prompt: 'pixel art', negative: '', source: 'partial' }) })
    await expect(createWailsPlatform().translatePrompt('未识别的主体, 像素风', '')).rejects.toThrow('翻译结果不完整')
  })
})
