import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Generate from './Generate.vue'
import ReferenceImagePicker from '../components/ReferenceImagePicker.vue'
import StyleTemplateGrid from '../components/StyleTemplateGrid.vue'
import { ASSET_STYLES } from '../lib/assetStyles'
import { projectStyleFragment } from '../lib/promptGlossary'
import { useAppStore } from '../stores/app'
import { platform } from '../platform'
import { confirmDialog } from '../lib/dialogs'
import { clearViewState } from '../lib/viewState'
import type { ReferenceImage } from '../lib/referenceImage'
import type { AIJob, AIJobRequest, LocalPromptInput, PreparedLocalPrompt } from '../domain/types'

vi.mock('../lib/dialogs', async (original) => ({ ...await original<object>(), confirmDialog: vi.fn() }))
const source: ReferenceImage = { name: '海岸参考.png', width: 512, height: 256, dataURL: 'data:image/png;base64,AA==' }
let wrapper: VueWrapper | null = null

beforeEach(() => {
  clearViewState()
  vi.mocked(confirmDialog).mockResolvedValue(true)
})
afterEach(() => { wrapper?.unmount(); wrapper = null; vi.restoreAllMocks(); vi.clearAllMocks() })

async function setup() {
  const pinia = createPinia()
  const store = useAppStore(pinia)
  await store.boot()
  await store.openProject(store.recent[0]!.path)
  await store.loadAISettings()
  // 固定为产品支持参考图的 SD1.5 档案；能力边界由专门用例验证。
  store.patchSettings({
    generation: { ...store.session!.project.settings.generation },
    styleGuide: { ...store.session!.project.settings.styleGuide, styleId: undefined, stylePrompt: '', negativePrompt: '' },
  })
  wrapper = mount(Generate, { global: { plugins: [pinia] } })
  await flushPromises()
  const submit = vi.spyOn(platform, 'submitAIJob').mockImplementation(async (request: AIJobRequest) => ({
    ...request, id: 'ref-test-job', state: 'queued', progress: 0, stage: '排队中', images: [], createdAt: '', updatedAt: '',
  } as AIJob))
  await wrapper.find('textarea').setValue('coastal village')
  return { store, submit, pinia }
}

async function click(label: string) {
  const button = wrapper!.findAll('button').find((item) => item.text().trim() === label || (label === '提交到队列' && item.text().includes(label)))
  expect(button).toBeTruthy()
  await button!.trigger('click')
  await flushPromises()
}

function attachReference() {
  wrapper!.findComponent(ReferenceImagePicker).vm.$emit('update:modelValue', { ...source })
  return flushPromises()
}

function translationFake() {
  let input: LocalPromptInput = { prompt: '', negativePrompt: '' }
  const value = (translated: boolean): PreparedLocalPrompt => ({
    preparedId: 'generate-prepared', originalPrompt: input.prompt, originalNegative: input.negativePrompt,
    effectivePrompt: input.prompt, effectiveNegative: input.negativePrompt,
    prompt: translated ? 'coastal village in moonlight' : input.prompt,
    negative: translated ? 'no writing' : input.negativePrompt,
    needsTranslation: !translated, source: translated ? 'api' : 'dictionary',
    textTarget: { baseUrl: 'http://text.invalid', model: 'test-text' },
    expiresAt: new Date(Date.now() + 60_000).toISOString(),
  })
  const prepare = vi.spyOn(platform, 'prepareLocalPrompt').mockImplementation(async (source) => { input = source; return value(false) })
  const translate = vi.spyOn(platform, 'translatePreparedPrompt').mockImplementation(async () => value(true))
  const cancel = vi.spyOn(platform, 'cancelPreparedPrompt').mockResolvedValue(undefined)
  return { prepare, translate, cancel, value }
}

describe('Generate explicit prompt defaults', () => {
  async function pickStyle(index: number) {
    const button = wrapper!.findAll('button').find((item) => item.attributes('title')?.includes('风格模板'))!
    await button.trigger('click'); await flushPromises()
    wrapper!.findComponent(StyleTemplateGrid).vm.$emit('pick', ASSET_STYLES[index]!)
    await flushPromises()
  }
  async function clearStyle() {
    await wrapper!.findAll('button').find((item) => item.attributes('title')?.includes('风格模板'))!.trigger('click')
    await flushPromises()
    wrapper!.findComponent(StyleTemplateGrid).vm.$emit('clear')
    await flushPromises()
  }
  it.each(['comfyui', 'openai'] as const)('submits only typed text with empty negative for %s without a style', async (provider) => {
    const { store, submit } = await setup()
    store.patchSettings({ styleGuide: { ...store.session!.project.settings.styleGuide, stylePrompt: '', negativePrompt: 'hidden default must not send' }, generation: { trigger: '' } })
    await wrapper!.find('select').setValue(provider)
    await click('提交到队列')
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ prompt: 'coastal village', negativePrompt: '' }))
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({ detail: expect.stringContaining('提示词：coastal village\n负面提示词：（空）') }))
    expect(store.styleGuideText()).toBe('')
  })
  it('shows template negatives, then restores untouched handwritten content on cancellation', async () => {
    const { store, submit } = await setup()
    await wrapper!.findAll('textarea')[1]!.setValue('no hats')
    await pickStyle(0)
    expect((wrapper!.findAll('textarea')[1]!.element as HTMLTextAreaElement).value).toContain('no hats, blurry')
    const metadata = { ...store.session!.project.settings.styleGuide }
    await clearStyle()
    expect((wrapper!.findAll('textarea')[1]!.element as HTMLTextAreaElement).value).toBe('no hats')
    expect(store.session!.project.settings.styleGuide).toMatchObject({ stylePrompt: '', negativePrompt: '', outline: metadata.outline, light: metadata.light, maxColors: metadata.maxColors, perspective: metadata.perspective })
    await click('提交到队列')
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ prompt: 'coastal village', negativePrompt: 'no hats' }))
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({ detail: expect.stringContaining('提示词：coastal village\n负面提示词：no hats') }))
  })
  it('preserves user-rewritten negative text instead of deleting matching keywords', async () => {
    await setup()
    await pickStyle(0)
    await wrapper!.findAll('textarea')[1]!.setValue('watermark on clothing, no hats')
    await clearStyle()
    expect((wrapper!.findAll('textarea')[1]!.element as HTMLTextAreaElement).value).toBe('watermark on clothing, no hats')
  })
  it('switches templates without stacking template negatives or removing handwritten text', async () => {
    await setup()
    await wrapper!.findAll('textarea')[1]!.setValue('no hats')
    await pickStyle(0)
    await pickStyle(1)
    const value = (wrapper!.findAll('textarea')[1]!.element as HTMLTextAreaElement).value
    expect(value).toBe(`no hats, ${ASSET_STYLES[1]!.guide.negativePrompt}`)
    expect(value.match(/blurry/g)).toHaveLength(1)
    expect(value).not.toContain('excessive detail')
  })
  it.each([false, true])('tracks template autofill across navigation and settings cancellation: cleared=%s', async (clearInSettings) => {
    const { store, pinia } = await setup()
    await wrapper!.findAll('textarea')[1]!.setValue('no hats')
    await pickStyle(0)
    const filled = (wrapper!.findAll('textarea')[1]!.element as HTMLTextAreaElement).value
    wrapper!.unmount(); wrapper = null
    if (clearInSettings) store.patchSettings({ styleGuide: { ...store.session!.project.settings.styleGuide, stylePrompt: '', negativePrompt: '' } })
    wrapper = mount(Generate, { global: { plugins: [pinia] } })
    await flushPromises()
    if (!clearInSettings) {
      expect((wrapper.findAll('textarea')[1]!.element as HTMLTextAreaElement).value).toBe(filled)
      await clearStyle()
    }
    expect((wrapper.findAll('textarea')[1]!.element as HTMLTextAreaElement).value).toBe('no hats')
    expect((wrapper.findAll('textarea')[0]!.element as HTMLTextAreaElement).value).toBe('coastal village')
  })
  it('keeps explicitly configured custom style in cloud preview without changing typed negative', async () => {
    const { store, submit } = await setup()
    store.patchSettings({ styleGuide: { ...store.session!.project.settings.styleGuide, stylePrompt: 'custom glass texture', negativePrompt: 'not implicitly sent' } })
    await wrapper!.find('select').setValue('openai')
    await wrapper!.findAll('textarea')[1]!.setValue('no hats')
    await click('提交到队列')
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ negativePrompt: 'no hats' }))
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({ detail: expect.stringContaining(`提示词：coastal village, ${projectStyleFragment(store.session!.project.settings.styleGuide)}\n负面提示词：no hats`) }))
  })
})

describe('Generate HD2D effective requests', () => {
  async function hd2d() {
    const context = await setup()
    await wrapper!.findAll('button').find((item) => item.attributes('title')?.includes('风格模板'))!.trigger('click')
    await flushPromises()
    wrapper!.findComponent(StyleTemplateGrid).vm.$emit('pick', ASSET_STYLES.find((style) => style.id === 'hd2d')!)
    await flushPromises()
    return context
  }
  it.each(['openai', 'comfyui'] as const)('composes once before preparation, preview and %s submit without changing the draft', async (provider) => {
    const { store, submit } = await hd2d()
    expect(store.session!.project.settings.styleGuide).toMatchObject({ styleId: 'hd2d' })
    await wrapper!.find('select').setValue(provider)
    const prepare = vi.spyOn(platform, 'prepareLocalPrompt').mockImplementation(async (input) => {
      const prompt = `${input.prompt}, ${projectStyleFragment(store.session!.project.settings.styleGuide)}`
      return {
        preparedId: 'hd2d-effective', originalPrompt: input.prompt, originalNegative: input.negativePrompt,
        effectivePrompt: prompt, effectiveNegative: input.negativePrompt,
        prompt, negative: input.negativePrompt, needsTranslation: false, source: 'dictionary',
        textTarget: { baseUrl: '', model: '' }, expiresAt: new Date(Date.now() + 60_000).toISOString(),
      }
    })
    if (provider === 'comfyui') await click('翻译提示词')
    await click('提交到队列')
    expect(submit).toHaveBeenCalledTimes(1)
    const request = submit.mock.calls[0]![0]
    expect(request.prompt).toMatch(/full body.*feet/i)
    expect(request.prompt.match(/full body/gi)).toHaveLength(1)
    if (provider === 'comfyui') {
      expect(prepare).toHaveBeenCalledTimes(1)
      expect(prepare).toHaveBeenCalledWith({ prompt: request.prompt, negativePrompt: request.negativePrompt })
    }
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({ detail: expect.stringContaining(`提示词：${request.prompt}, ${projectStyleFragment(store.session!.project.settings.styleGuide)}`) }))
    expect((wrapper!.find('textarea').element as HTMLTextAreaElement).value).toBe('coastal village')
    await wrapper!.findAll('button').find((item) => item.attributes('title')?.includes('风格模板'))!.trigger('click')
    await flushPromises()
    wrapper!.findComponent(StyleTemplateGrid).vm.$emit('clear')
    await flushPromises()
    expect(store.session!.project.settings.styleGuide).not.toHaveProperty('styleId')
  })
})

describe('Generate prepared local prompts', () => {
  it('prepares without replacing Chinese and reuses the manual result for generation', async () => {
    const { submit } = await setup()
    const { prepare, translate } = translationFake()
    await wrapper!.findAll('textarea')[0]!.setValue('月光下的海岸村庄')
    await wrapper!.findAll('textarea')[1]!.setValue('不要文字')
    await attachReference()
    await click('翻译提示词')
    expect(prepare).toHaveBeenCalledWith({ prompt: '月光下的海岸村庄', negativePrompt: '不要文字' })
    expect((wrapper!.findAll('textarea')[0]!.element as HTMLTextAreaElement).value).toBe('月光下的海岸村庄')
    expect((wrapper!.findAll('textarea')[1]!.element as HTMLTextAreaElement).value).toBe('不要文字')
    expect(wrapper!.text()).toContain('下次生成将复用')
    await click('提交到队列')
    expect(prepare).toHaveBeenCalledTimes(1)
    expect(translate).toHaveBeenCalledTimes(1)
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({ detail: expect.stringContaining('提示词：coastal village in moonlight\n负面提示词：no writing') }))
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ prompt: '月光下的海岸村庄', negativePrompt: '不要文字', preparedPromptId: 'generate-prepared' }))
  })

  it('cancels without submitting when final generation confirmation is declined', async () => {
    const { submit } = await setup()
    const { cancel } = translationFake()
    vi.mocked(confirmDialog).mockResolvedValueOnce(true).mockResolvedValueOnce(true).mockResolvedValueOnce(false)
    await click('提交到队列')
    expect(submit).not.toHaveBeenCalled()
    expect(cancel).toHaveBeenCalledWith('generate-prepared')
  })

  it.each(['input', 'style', 'profile', 'settings', 'unmount'] as const)('discards late translation after %s changes', async (change) => {
    const { store, submit } = await setup()
    const { translate, cancel, value } = translationFake()
    let finish!: (prepared: PreparedLocalPrompt) => void
    translate.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
    await click('翻译提示词')
    expect(finish).toBeTypeOf('function')
    expect(wrapper!.findAll('button').find((item) => item.text().includes('提交到队列'))!.attributes('disabled')).toBeDefined()
    if (change === 'input') await wrapper!.find('textarea').setValue('新的中文原稿')
    if (change === 'style') store.patchSettings({ styleGuide: { ...store.session!.project.settings.styleGuide, negativePrompt: '新的排除项' } })
    if (change === 'profile') store.patchSettings({ generation: { trigger: 'new-trigger' } })
    if (change === 'settings') store.aiSettings = { ...store.aiSettings!, defaultProvider: 'openai' }
    if (change === 'unmount') { wrapper!.unmount(); wrapper = null }
    finish(value(true))
    await flushPromises()
    expect(submit).not.toHaveBeenCalled()
    expect(cancel).toHaveBeenCalledWith('generate-prepared')
    expect(confirmDialog).toHaveBeenCalledTimes(1)
    if (change === 'input') expect((wrapper!.find('textarea').element as HTMLTextAreaElement).value).toBe('新的中文原稿')
  })

  it('does not prepare or submit after a swallowed project save failure', async () => {
    const { store, submit } = await setup()
    const { prepare } = translationFake()
    vi.spyOn(store, 'saveNow').mockImplementation(async () => { store.saveState = 'error' })
    await click('提交到队列')
    expect(prepare).not.toHaveBeenCalled()
    expect(submit).not.toHaveBeenCalled()
    expect(wrapper!.text()).toContain('项目尚未保存')
  })
})

describe('text-to-image with optional reference', () => {
  it.each(['comfyui', 'openai'] as const)('omits redundant model labels for %s while keeping generation controls', async (provider) => {
    await setup()
    await wrapper!.find('select').setValue(provider)
    expect(wrapper!.text()).not.toContain('预计模型')
    expect(wrapper!.text()).not.toContain('模型 · SDXL')
    expect(wrapper!.find('[title="本地模型内置且固定"]').exists()).toBe(false)
    expect(wrapper!.findComponent(ReferenceImagePicker).exists()).toBe(true)
    const submitButton = wrapper!.findAll('button').find((item) => item.text().includes('提交到队列'))!
    expect(submitButton.exists()).toBe(true)
    expect(submitButton.text()).toContain('Ctrl+Enter')
  })
  it('always offers the optional reference input', async () => {
    const { submit } = await setup()
    await flushPromises()
    expect(wrapper!.findComponent(ReferenceImagePicker).exists()).toBe(true)
    await attachReference()
    await click('提交到队列')
    expect(submit.mock.calls[0]![0].referenceImage).toBe(source.dataURL)
  })

  it('submits plain text-to-image when no reference is attached', async () => {
    const { submit } = await setup()
    expect(wrapper!.findComponent(ReferenceImagePicker).props('modelValue')).toBeNull()
    const button = wrapper!.findAll('button').find((item) => item.text().includes('提交到队列'))!
    expect(button.attributes('disabled')).toBeUndefined()
    await click('提交到队列')
    expect(submit).toHaveBeenCalledOnce()
    const request = submit.mock.calls[0]![0]
    expect(request.prompt).toBe('coastal village')
    expect(request.referenceImage).toBeUndefined()
    expect(request.referenceWeight).toBeUndefined()
    expect(request.mode).toBeUndefined()
    expect(request.baseImage).toBeUndefined()
    expect(request.mask).toBeUndefined()
  })

  it('adds the image as an IP-Adapter reference without turning the job into inpaint', async () => {
    const { submit } = await setup()
    await attachReference()
    await wrapper!.find('input[aria-label="参考权重"]').setValue('0.9')
    await click('提交到队列')
    expect(submit).toHaveBeenCalledOnce()
    const request = submit.mock.calls[0]![0]
    expect(request).toMatchObject({ prompt: 'coastal village', referenceImage: source.dataURL, referenceWeight: 0.9 })
    expect(request.mode).toBeUndefined()
    expect(request.baseImage).toBeUndefined()
    expect(request.mask).toBeUndefined()
  })

  it('discloses the image and hides the local-only weight before a cloud submission', async () => {
    const { submit } = await setup()
    await wrapper!.findAll('select').find((select) => select.text().includes('OpenAI'))!.setValue('openai')
    await attachReference()
    expect(wrapper!.find('input[aria-label="参考权重"]').exists()).toBe(false)
    vi.mocked(confirmDialog).mockResolvedValueOnce(false)
    await click('提交到队列')
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({
      message: expect.stringContaining('将上传所选参考图'),
      detail: expect.stringContaining('海岸参考.png（512×256）'),
    }))
    expect(submit).not.toHaveBeenCalled()
    await click('提交到队列')
    expect(submit.mock.calls[0]![0]).toMatchObject({ referenceImage: source.dataURL, provider: 'openai' })
    expect(submit.mock.calls[0]![0].referenceWeight).toBeUndefined()
    expect(submit.mock.calls[0]![0].baseImage).toBeUndefined()
  })

  it('keeps the reference removable and restores it from the draft on remount', async () => {
    const { pinia } = await setup()
    await attachReference()
    wrapper!.unmount()
    wrapper = mount(Generate, { global: { plugins: [pinia] } })
    await flushPromises()
    expect(wrapper.findComponent(ReferenceImagePicker).props('modelValue')).toEqual(source)
    const remove = wrapper.find('[aria-label="移除参考图"]')
    expect(remove.exists()).toBe(true)
    await remove.trigger('click')
    await flushPromises()
    expect(wrapper.findComponent(ReferenceImagePicker).props('modelValue')).toBeNull()
    expect(wrapper.find('input[aria-label="参考权重"]').exists()).toBe(false)
  })

  it('does not carry a removed reference into the next submission', async () => {
    const { submit } = await setup()
    await attachReference()
    await wrapper!.find('[aria-label="移除参考图"]').trigger('click')
    await flushPromises()
    await click('提交到队列')
    expect(submit.mock.calls[0]![0].referenceImage).toBeUndefined()
    expect(submit.mock.calls[0]![0].referenceWeight).toBeUndefined()
  })
})
