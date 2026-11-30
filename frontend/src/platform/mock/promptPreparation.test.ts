import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AIJobRequest, AISettingsInput } from '../../domain/types'
import type { Platform } from '../types'
import { createMockPlatform } from './index'

const unknown = '戴着琉璃面具的钟表匠'
const input = { prompt: '木桶，居中', negativePrompt: '模糊' }
const request = (prompt = input.prompt, negativePrompt = input.negativePrompt): AIJobRequest => ({
  provider: 'comfyui', prompt, negativePrompt, width: 64, height: 64,
  count: 1, seed: 1, assetType: 'sprite', name: 'fixture',
})
const fetchSpy = vi.fn(() => { throw new Error('Mock must never fetch') })

async function fixture(): Promise<Platform> {
  const platform = createMockPlatform({ persist: false, seedDemo: true })
  const recent = await platform.listRecent()
  await platform.openProject(recent[0]!.path)
  return platform
}
async function configure(platform: Platform, patch: Partial<AISettingsInput['openai']> = {}) {
  const settings = await platform.getAISettings()
  return platform.saveAISettings({
    defaultProvider: settings.defaultProvider, comfy: settings.comfy,
    openai: { ...settings.openai, apiKey: 'shared-fixture-secret', ...patch },
  })
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-11-30T12:00:00Z'))
  fetchSpy.mockClear()
  vi.stubGlobal('fetch', fetchSpy)
})
afterEach(() => {
  expect(fetchSpy).not.toHaveBeenCalled()
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('mock prepared local prompts', () => {
  it.each(['comfyui', 'openai'] as const)('leaves default metadata inactive in prepared and ordinary %s requests', async (provider) => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.styleGuide = { ...session.project.settings.styleGuide, stylePrompt: '', negativePrompt: 'default negative must not send' }
    session.project.settings.generation = { trigger: '' }
    await p.saveProject(session.project)
    const draft = await p.prepareLocalPrompt({ prompt: 'a wooden barrel', negativePrompt: '' })
    expect(draft).toMatchObject({ effectivePrompt: 'a wooden barrel', effectiveNegative: '', prompt: 'a wooden barrel', negative: '', needsTranslation: false })
    const ordinary = await p.submitAIJob({ ...request('a wooden barrel', ''), provider })
    expect(ordinary.prompt).toBe('a wooden barrel')
    expect(ordinary.negativePrompt).toBe('')
    const approved = await p.submitAIJob({ ...request('a wooden barrel', ''), preparedPromptId: draft.preparedId })
    expect(approved.prompt).toBe('a wooden barrel')
    expect(approved.negativePrompt).toBe('')
  })
  it('leaves explicit trigger active after a style is cleared and invalidates old approval', async () => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.styleGuide.stylePrompt = 'custom texture'
    session.project.settings.generation = { trigger: 'chosen-trigger' }
    await p.saveProject(session.project)
    const active = await p.prepareLocalPrompt({ prompt: 'barrel', negativePrompt: '' })
    expect(active.prompt).toContain('custom texture')
    session.project.settings.styleGuide.stylePrompt = ''
    await p.saveProject(session.project)
    await expect(p.translatePreparedPrompt(active.preparedId)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    const cleared = await p.prepareLocalPrompt({ prompt: 'barrel', negativePrompt: '' })
    expect(cleared.prompt).toBe('chosen-trigger, barrel')
    expect(cleared.negative).toBe('')
  })
  it('prepares locally without a key, keeps originals, and consumes styled dictionary text once', async () => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.styleGuide.stylePrompt = 'pixel art'
    await p.saveProject(session.project)
    const prepared = await p.prepareLocalPrompt(input)
    expect(prepared).toMatchObject({ originalPrompt: input.prompt, originalNegative: input.negativePrompt,
      source: 'dictionary', needsTranslation: false, expiresAt: '2026-11-30T12:05:00.000Z' })
    expect(prepared.prompt).toContain('barrel')
    expect(prepared.negative).toContain('blurry')
    expect(prepared.prompt).not.toMatch(/\p{Script=Han}/u)
    expect(await p.translatePreparedPrompt(prepared.preparedId)).toEqual(prepared)
    const job = await p.submitAIJob({ ...request(), preparedPromptId: prepared.preparedId })
    expect(job.prompt).toBe(prepared.prompt)
    expect(job.negativePrompt).toBe(prepared.negative)
    expect(job.prompt.match(/1px dark outline/g)).toHaveLength(1)
    expect(job.prompt).not.toContain('solid colour background')
    expect(job.prompt).toContain('three-quarter top-down view')
    await expect(p.submitAIJob({ ...request(), preparedPromptId: prepared.preparedId }))
      .rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    expect(await p.listAIJobs()).toHaveLength(1)
  })

  it('requires explicit translation of unknown text and uses a labelled deterministic English fixture', async () => {
    const p = await fixture()
    await configure(p)
    const draft = await p.prepareLocalPrompt({ prompt: unknown, negativePrompt: '模糊' })
    expect(draft.needsTranslation).toBe(true)
    expect(draft.prompt).toContain(unknown)
    await expect(p.submitAIJob({ ...request(unknown), preparedPromptId: draft.preparedId }))
      .rejects.toMatchObject({ code: 'PROMPT_TRANSLATION_REQUIRED' })
    const approved = await p.translatePreparedPrompt(draft.preparedId)
    expect(approved).toMatchObject({ source: 'api', needsTranslation: false,
      originalPrompt: unknown, preparedId: draft.preparedId, expiresAt: draft.expiresAt })
    expect(approved.prompt).toContain('[browser mock translation] a clockmaker wearing a glass mask')
    expect(approved.prompt + approved.negative).not.toMatch(/\p{Script=Han}/u)
    const job = await p.submitAIJob({ ...request(unknown), preparedPromptId: draft.preparedId })
    expect(job.prompt).toBe(approved.prompt)
    expect(job.negativePrompt).toBe(approved.negative)
  })

  it('checks unknown style, submitted negative and profile text without adding style negatives', async () => {
    const p = await fixture()
    await configure(p)
    const session = (await p.getSession())!
    session.project.settings.styleGuide.stylePrompt = '琉璃质感'
    session.project.settings.styleGuide.negativePrompt = '破碎的面具'
    session.project.settings.generation = { trigger: '发光齿轮', seed: 42 }
    await p.saveProject(session.project)
    const customInput = { ...input, negativePrompt: '面具裂痕' }
    const draft = await p.prepareLocalPrompt(customInput)
    expect(draft.effectivePrompt).toContain('琉璃质感')
    expect(draft.effectivePrompt).toMatch(/^发光齿轮, /)
    expect(draft.effectiveNegative).toBe(customInput.negativePrompt)
    expect(draft.effectiveNegative).not.toContain('破碎的面具')
    expect(draft.needsTranslation).toBe(true)
    const approved = await p.translatePreparedPrompt(draft.preparedId)
    expect(approved.source).toBe('api')
    expect(approved.prompt + approved.negative).not.toMatch(/\p{Script=Han}/u)
    expect(approved.prompt).toContain('[browser mock translation]')
    const job = await p.submitAIJob({ ...request(customInput.prompt, customInput.negativePrompt), preparedPromptId: draft.preparedId })
    expect(job.prompt).toBe(approved.prompt)
    expect(job.negativePrompt).toBe(approved.negative)
  })

  it('keeps a configured English profile trigger exactly once', async () => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.generation = { trigger: 'fixture-lora-trigger' }
    await p.saveProject(session.project)
    const draft = await p.prepareLocalPrompt(input)
    const job = await p.submitAIJob({ ...request(), preparedPromptId: draft.preparedId })
    expect(job.prompt.match(/fixture-lora-trigger/g)).toHaveLength(1)
    expect(job.prompt).toBe(draft.prompt)
  })

  it.each([
    { textProvider: 'own' as const, textBaseUrl: '', textApiKey: 'own-fixture-secret' },
    { textProvider: 'own' as const, textBaseUrl: 'https://text.invalid/v1', textClearKey: true },
    { textProvider: 'shared' as const, clearKey: true },
  ])('does not fall back for missing active route configuration: %j', async (patch) => {
    const p = await fixture()
    await configure(p, patch)
    const draft = await p.prepareLocalPrompt({ prompt: unknown, negativePrompt: '' })
    expect(draft.needsTranslation).toBe(true)
    await expect(p.translatePreparedPrompt(draft.preparedId)).rejects.toMatchObject({ code: 'PROVIDER_AUTH' })
    await expect(p.translatePrompt(unknown, '')).rejects.toMatchObject({ code: 'PROVIDER_AUTH' })
    expect(await p.listAIJobs()).toEqual([])
  })

  it('uses own route only and removes URL userinfo, query and fragment from prepared views', async () => {
    const p = await fixture()
    await configure(p, { textProvider: 'own',
      textBaseUrl: 'https://fixture-user:fixture-password@text.invalid/v1?token=fixture-query#fixture-fragment',
      textApiKey: 'own-fixture-secret', textModel: 'fixture-text-model', clearKey: true })
    const draft = await p.prepareLocalPrompt({ prompt: unknown, negativePrompt: '' })
    expect(draft.textTarget).toEqual({ baseUrl: 'https://text.invalid/v1', model: 'fixture-text-model' })
    const approved = await p.translatePreparedPrompt(draft.preparedId)
    expect(approved.source).toBe('api')
    expect(JSON.stringify([draft, approved])).not.toMatch(/fixture-user|fixture-password|fixture-query|fixture-fragment|own-fixture-secret|shared-fixture-secret/)
  })

  it.each(['not-a-url', 'javascript:alert(1)', 'file:///fixture-secret'])('never exposes an invalid route %s', async (url) => {
    const p = await fixture()
    await configure(p, { textProvider: 'own', textBaseUrl: url, textApiKey: 'own-fixture-secret' })
    const draft = await p.prepareLocalPrompt({ prompt: unknown, negativePrompt: '' })
    expect(draft.textTarget.baseUrl).toBe('')
    await expect(p.translatePreparedPrompt(draft.preparedId)).rejects.toMatchObject({ code: 'PROVIDER_AUTH' })
  })

  it('makes cancel idempotent, prevents later translation/submission and does not queue', async () => {
    const p = await fixture()
    const draft = await p.prepareLocalPrompt(input)
    await p.cancelPreparedPrompt(draft.preparedId)
    await p.cancelPreparedPrompt(draft.preparedId)
    await expect(p.translatePreparedPrompt(draft.preparedId)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    await expect(p.submitAIJob({ ...request(), preparedPromptId: draft.preparedId })).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    expect(await p.listAIJobs()).toEqual([])
  })

  it('expires at exactly five minutes without translation extending the TTL', async () => {
    const p = await fixture()
    await configure(p)
    const draft = await p.prepareLocalPrompt({ prompt: unknown, negativePrompt: '' })
    vi.setSystemTime(Date.now() + 299999)
    expect((await p.translatePreparedPrompt(draft.preparedId)).expiresAt).toBe(draft.expiresAt)
    vi.setSystemTime(Date.now() + 1)
    await expect(p.translatePreparedPrompt(draft.preparedId)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    await expect(p.submitAIJob({ ...request(unknown, ''), preparedPromptId: draft.preparedId })).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
  })

  it('bounds its cache to 32 entries per platform', async () => {
    const p = await fixture()
    const first = await p.prepareLocalPrompt(input)
    const second = await p.prepareLocalPrompt(input)
    for (let i = 0; i < 31; i++) await p.prepareLocalPrompt(input)
    await expect(p.translatePreparedPrompt(first.preparedId)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    expect(await p.translatePreparedPrompt(second.preparedId)).toEqual(second)
  })

  it('isolates platform instances and returns detached approval objects', async () => {
    const p = await fixture(), other = await fixture()
    const draft = await p.prepareLocalPrompt(input)
    const id = draft.preparedId, approvedText = draft.prompt
    draft.prompt = 'tampered'; draft.needsTranslation = false
    await expect(other.translatePreparedPrompt(id)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    const job = await p.submitAIJob({ ...request(), preparedPromptId: id })
    expect(job.prompt).toBe(approvedText)
  })

  it.each(['prompt', 'negative', 'mode', 'provider'] as const)('rejects changed submission %s without consuming the original approval', async (change) => {
    const p = await fixture()
    const draft = await p.prepareLocalPrompt(input)
    const changed = { ...request(), preparedPromptId: draft.preparedId }
    if (change === 'prompt') changed.prompt += ' '
    if (change === 'negative') changed.negativePrompt += ' '
    if (change === 'mode') { changed.mode = 'inpaint'; changed.baseImage = 'fixture'; changed.mask = 'fixture' }
    if (change === 'provider') changed.provider = 'openai'
    await expect(p.submitAIJob(changed)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_MISMATCH' })
    expect(await p.listAIJobs()).toEqual([])
    expect((await p.submitAIJob({ ...request(), preparedPromptId: draft.preparedId })).prompt).toBe(draft.prompt)
  })

  it.each(['style', 'profile', 'project', 'close', 'textModel', 'textRoute', 'textKey', 'sharedKey', 'sharedBase'] as const)
  ('invalidates existing preparations when %s changes', async (change) => {
    const p = await fixture()
    await configure(p)
    const draft = await p.prepareLocalPrompt(input)
    const session = (await p.getSession())!
    if (change === 'style') {
      session.project.settings.styleGuide.stylePrompt = 'changed style'
      await p.saveProject(session.project)
    } else if (change === 'profile') {
      session.project.settings.generation = { trigger: 'changed trigger' }
      await p.saveProject(session.project)
    } else if (change === 'project') {
      await p.createProject({ parentDir: 'C:\\Fixtures', name: 'Other', engine: 'godot', tileSize: 32, template: 'blank', paletteId: 'default' })
    } else if (change === 'close') {
      await p.closeProject()
    } else {
      const patches = {
        textModel: { textModel: 'changed-model' }, textRoute: { textProvider: 'own' as const },
        textKey: { textApiKey: 'changed-own-secret' }, sharedKey: { apiKey: 'changed-shared-secret' },
        sharedBase: { baseUrl: 'https://changed.invalid/v1' },
      }
      await configure(p, patches[change])
    }
    await expect(p.translatePreparedPrompt(draft.preparedId)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    expect(await p.listAIJobs()).toEqual([])
  })

  it('does not revive approvals after switching away and back to a project or reverting style', async () => {
    const p = await fixture()
    const original = (await p.getSession())!
    const first = await p.prepareLocalPrompt(input)
    await p.closeProject(); await p.openProject(original.path)
    await expect(p.translatePreparedPrompt(first.preparedId)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
    const second = await p.prepareLocalPrompt(input)
    const modified = structuredClone(original.project)
    modified.settings.styleGuide.maxColors += 1
    await p.saveProject(modified); await p.saveProject(original.project)
    await expect(p.translatePreparedPrompt(second.preparedId)).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
  })

  it('does not consume approvals when unrelated image validation fails', async () => {
    const p = await fixture()
    const draft = await p.prepareLocalPrompt(input)
    await expect(p.submitAIJob({ ...request(), preparedPromptId: draft.preparedId, referenceImage: 'not png' }))
      .rejects.toMatchObject({ code: 'INVALID_REFERENCE' })
    expect((await p.submitAIJob({ ...request(), preparedPromptId: draft.preparedId })).prompt).toBe(draft.prompt)
  })

  it('prepares and submits inpaint with a prepended trigger but no project style', async () => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.generation = { trigger: 'generation-only' }
    await p.saveProject(session.project)
    const draft = await p.prepareLocalPrompt({ ...input, mode: 'inpaint' })
    expect(draft.effectivePrompt).toBe(`generation-only, ${input.prompt}`)
    expect(draft.effectiveNegative).toBe(input.negativePrompt)
    const job = await p.submitAIJob({ ...request(), mode: 'inpaint', preparedPromptId: draft.preparedId,
      baseImage: 'data:image/png;base64,fixture', mask: 'data:image/png;base64,fixture' })
    expect(job.prompt).toBe(draft.prompt)
    expect(job.prompt).not.toContain('pixel art')
    expect(job.prompt).toMatch(/^generation-only, /)
    expect(job.prompt.match(/generation-only/g)).toHaveLength(1)
    expect(job.prompt).not.toContain('1px dark outline')
  })

  it('preserves old no-ID submission semantics and does not fall back from an empty ID', async () => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.styleGuide.stylePrompt = 'pixel art'
    await p.saveProject(session.project)
    const job = await p.submitAIJob(request(unknown))
    expect(job.prompt).toContain(unknown)
    expect(job.prompt.match(/pixel art/g)).toHaveLength(1)
    await expect(p.submitAIJob({ ...request(), preparedPromptId: '' })).rejects.toMatchObject({ code: 'PREPARED_PROMPT_INVALID' })
  })

  it.each([
    { outline: 'tinted', light: 'top-right', perspective: 'side', maxColors: 12, expected: 'outline tinted by shading, light from the upper right, 12 colors or fewer, side view' },
    { outline: 'none', light: 'top', perspective: 'top-down', maxColors: 0, expected: 'no outline, light from the top, top-down view' },
    { outline: 'invalid', light: 'invalid', perspective: 'invalid', maxColors: -1, expected: '' },
  ])('matches backend prepared style rules without asset-type defaults: %j', async (style) => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.styleGuide = { ...session.project.settings.styleGuide, ...style, stylePrompt: 'custom texture', negativePrompt: 'must not append' }
    await p.saveProject(session.project)
    const draft = await p.prepareLocalPrompt({ prompt: 'barrel,  ', negativePrompt: 'blurry' })
    expect(draft.effectivePrompt).toBe(`barrel, ${[style.expected, 'custom texture'].filter(Boolean).join(', ')}`)
    expect(draft.effectiveNegative).toBe('blurry')
  })

  it('does not duplicate an existing style fragment or trigger, ignoring case', async () => {
    const p = await fixture()
    const session = (await p.getSession())!
    session.project.settings.styleGuide = { outline: 'none', light: '', perspective: '', maxColors: 0, stylePrompt: '', negativePrompt: '' }
    session.project.settings.generation = { trigger: 'clockwork' }
    await p.saveProject(session.project)
    const draft = await p.prepareLocalPrompt({ prompt: 'CLOCKWORK barrel, NO OUTLINE', negativePrompt: '' })
    expect(draft.effectivePrompt).toBe('CLOCKWORK barrel, NO OUTLINE')
  })

  it('requires translation for an unknown inpaint trigger and submits the approved English only', async () => {
    const p = await fixture()
    await configure(p)
    const session = (await p.getSession())!
    session.project.settings.generation = { trigger: unknown }
    await p.saveProject(session.project)
    const draft = await p.prepareLocalPrompt({ prompt: 'barrel', negativePrompt: '', mode: 'inpaint' })
    expect(draft.effectivePrompt).toBe(`${unknown}, barrel`)
    expect(draft.needsTranslation).toBe(true)
    const approved = await p.translatePreparedPrompt(draft.preparedId)
    expect(approved.prompt).toBe('[browser mock translation] a clockmaker wearing a glass mask, barrel')
    const job = await p.submitAIJob({ ...request('barrel', ''), mode: 'inpaint', preparedPromptId: draft.preparedId,
      baseImage: 'data:image/png;base64,fixture', mask: 'data:image/png;base64,fixture' })
    expect(job.prompt).toBe(approved.prompt)
  })

  it('keeps legacy translation strict, including supplementary Han and unknown negatives', async () => {
    const p = await fixture()
    expect(await p.translatePrompt('木桶', '模糊')).toEqual({ prompt: 'barrel', negative: 'blurry', source: 'dictionary' })
    await expect(p.translatePrompt('木桶', '𠀀')).rejects.toMatchObject({ code: 'PROVIDER_AUTH' })
    await configure(p)
    const legacy = await p.translatePrompt('木桶', '𠀀')
    expect(legacy.source).toBe('api')
    expect(legacy.prompt).toBe('barrel')
    expect(legacy.negative).toContain('[browser mock translation]')
    expect(legacy.prompt + legacy.negative).not.toMatch(/\p{Script=Han}/u)
  })
})
