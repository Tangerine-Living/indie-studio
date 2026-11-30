import { flushPromises, mount, TeleportStub } from '@vue/test-utils'
import type { VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AIJob, Asset } from '../domain/types'
import { closeLightbox, lightboxState } from '../lib/lightbox'
import { modalStack } from '../lib/modalStack'
import { useAppStore } from '../stores/app'
import ImageLightbox from './ImageLightbox.vue'
import InpaintDialog from './InpaintDialog.vue'
import { platform } from '../platform'
import { confirmDialog } from '../lib/dialogs'
import type { LocalPromptInput, PreparedLocalPrompt } from '../domain/types'

vi.mock('../lib/dialogs', async (original) => ({ ...await original<object>(), confirmDialog: vi.fn() }))
vi.mock('../platform', () => {
  let input: LocalPromptInput = { prompt: '', negativePrompt: '' }
  const prepared = (translated: boolean): PreparedLocalPrompt => ({
    preparedId: 'inpaint-prepared', originalPrompt: input.prompt, originalNegative: input.negativePrompt,
    effectivePrompt: input.prompt, effectiveNegative: input.negativePrompt,
    prompt: translated ? 'lantern character repair' : input.prompt,
    negative: input.negativePrompt, needsTranslation: !translated, source: translated ? 'api' : 'dictionary',
    textTarget: { baseUrl: 'http://text.invalid', model: 'test-text' },
    expiresAt: new Date(Date.now() + 60_000).toISOString(),
  })
  return { platform: {
    kind: 'mock', assetURL: vi.fn().mockResolvedValue('/base.png'),
    prepareLocalPrompt: vi.fn(async (value: LocalPromptInput) => { input = value; return prepared(false) }),
    translatePreparedPrompt: vi.fn(async () => prepared(true)),
    cancelPreparedPrompt: vi.fn().mockResolvedValue(undefined),
  } }
})

const COMPOSITE_URL = 'data:image/png;base64,composite'
const asset: Asset = {
  schemaVersion: 1, id: 'asset-1', name: '灯笼角色', type: 'sprite', currentVersion: '1',
  tags: [], status: 'draft', dimensions: { w: 64, h: 64 }, pivot: { x: 0, y: 0 },
  paletteId: '', questIds: [], license: '', source: { kind: 'generated' }, versions: [],
  createdAt: '2026-11-30T00:00:00Z', updatedAt: '2026-11-30T00:00:00Z',
}
const job: AIJob = {
  id: 'inpaint-1', provider: 'comfyui', state: 'running', progress: 0, stage: '',
  prompt: '灯笼角色 局部重绘', negativePrompt: '', width: 64, height: 64,
  count: 1, seed: 1, assetType: 'sprite', name: '灯笼角色', images: [],
  createdAt: '2026-11-30T00:00:00Z', updatedAt: '2026-11-30T00:00:00Z',
}
let dialog: VueWrapper | null = null
let viewer: VueWrapper | null = null

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(confirmDialog).mockReset().mockResolvedValue(true)
  closeLightbox()
  modalStack.value = []
  let painted = false
  const context = {
    getImageData: (_x: number, _y: number, width: number, height: number) => ({
      width, height, data: new Uint8ClampedArray(width * height * 4).fill(painted ? 255 : 0),
    }),
    drawImage: vi.fn(), fillRect: vi.fn(), putImageData: vi.fn(), beginPath: vi.fn(),
    arc: vi.fn(() => { painted = true }), fill: vi.fn(),
    clearRect: vi.fn(), save: vi.fn(), restore: vi.fn(),
  } as unknown as CanvasRenderingContext2D
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(context)
  vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue(COMPOSITE_URL)
  vi.spyOn(HTMLCanvasElement.prototype, 'getBoundingClientRect').mockReturnValue({
    x: 0, y: 0, left: 0, top: 0, right: 520, bottom: 520, width: 520, height: 520,
    toJSON: () => ({}),
  })
  vi.stubGlobal('Image', class {
    naturalWidth = 64
    naturalHeight = 64
    onload: (() => void) | null = null
    set src(_value: string) { queueMicrotask(() => this.onload?.()) }
  })
  vi.stubGlobal('requestAnimationFrame', vi.fn(() => 1))
  vi.stubGlobal('cancelAnimationFrame', vi.fn())
})

afterEach(() => {
  viewer?.unmount()
  dialog?.unmount()
  viewer = null
  dialog = null
  closeLightbox()
  modalStack.value = []
  document.body.innerHTML = ''
  document.body.style.overflow = ''
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

async function readyToSubmit() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const submitJob = vi.spyOn(useAppStore(), 'submitAIJob').mockResolvedValue(job)
  dialog = mount(InpaintDialog, {
    props: { open: false, asset },
    attachTo: document.body,
    global: { plugins: [pinia], stubs: { Teleport: TeleportStub } },
  })
  viewer = mount(ImageLightbox, { attachTo: document.body, global: { stubs: { Teleport: TeleportStub } } })
  await dialog.setProps({ open: true })
  await flushPromises()
  const canvas = dialog.get('canvas')
  ;(canvas.element as HTMLCanvasElement).setPointerCapture = vi.fn()
  await canvas.trigger('pointerdown', { button: 0, clientX: 32, clientY: 32, pointerId: 1 })
  await canvas.trigger('pointerup')
  const submit = dialog.findAll('button').find((button) => button.text().includes('提交局部重绘'))!
  expect(submit.attributes('disabled')).toBeUndefined()
  return { submit, submitJob }
}

async function generatePreview() {
  const { submit } = await readyToSubmit()
  await submit.trigger('click')
  await flushPromises()
  useAppStore().aiJobs = [{
    ...job, state: 'done', progress: 100,
    images: [{ index: 0, file: 'result.png', url: '/raw-generated.png', width: 64, height: 64 }],
  }]
  await flushPromises()
  return dialog!.get('button[aria-label="放大查看局部重绘结果"]')
}

describe('InpaintDialog prepared local prompt', () => {
  it('keeps the Chinese draft and sends only text to preparation before confirming the generated English', async () => {
    const { submit, submitJob } = await readyToSubmit()
    await submit.trigger('click')
    await flushPromises()
    expect(platform.prepareLocalPrompt).toHaveBeenCalledWith({ prompt: '灯笼角色 局部重绘', negativePrompt: '', mode: 'inpaint' })
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({
      title: '发送到本地 ComfyUI', detail: expect.stringContaining('提示词：lantern character repair'),
    }))
    expect(submitJob).toHaveBeenCalledWith(expect.objectContaining({ prompt: '灯笼角色 局部重绘', preparedPromptId: 'inpaint-prepared', baseImage: COMPOSITE_URL, mask: COMPOSITE_URL }))
    expect((dialog!.get('textarea').element as HTMLTextAreaElement).value).toBe('灯笼角色 局部重绘')
  })

  it('does not submit when the final local generation confirmation is canceled', async () => {
    const { submit, submitJob } = await readyToSubmit()
    vi.mocked(confirmDialog).mockResolvedValueOnce(true).mockResolvedValueOnce(true).mockResolvedValueOnce(false)
    await submit.trigger('click')
    await flushPromises()
    expect(submitJob).not.toHaveBeenCalled()
    expect(platform.cancelPreparedPrompt).toHaveBeenCalledWith('inpaint-prepared')
  })

  it.each(['prompt', 'mask', 'close'] as const)('ignores a late translation after %s changes', async (change) => {
    const { submit, submitJob } = await readyToSubmit()
    const prepared = await platform.prepareLocalPrompt({ prompt: '灯笼角色 局部重绘', negativePrompt: '', mode: 'inpaint' })
    let finish!: (value: PreparedLocalPrompt) => void
    vi.mocked(platform.translatePreparedPrompt).mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
    await submit.trigger('click')
    await flushPromises()
    expect(finish).toBeTypeOf('function')
    if (change === 'prompt') await dialog!.get('textarea').setValue('新的手部描述')
    if (change === 'mask') await dialog!.get('[title="清空整张蒙版"]').trigger('click')
    if (change === 'close') await dialog!.setProps({ open: false })
    finish({ ...prepared, prompt: 'late translated repair', needsTranslation: false, source: 'api' })
    await flushPromises()
    expect(submitJob).not.toHaveBeenCalled()
    expect(confirmDialog).toHaveBeenCalledTimes(1)
    expect(platform.cancelPreparedPrompt).toHaveBeenCalledWith('inpaint-prepared')
    if (change === 'prompt') expect((dialog!.get('textarea').element as HTMLTextAreaElement).value).toBe('新的手部描述')
  })

  it('reports preparation errors inline without submitting', async () => {
    const { submit, submitJob } = await readyToSubmit()
    vi.mocked(platform.translatePreparedPrompt).mockRejectedValueOnce(new Error('文本模型不可用'))
    await submit.trigger('click')
    await flushPromises()
    expect(dialog!.text()).toContain('文本模型不可用')
    expect(submitJob).not.toHaveBeenCalled()
  })

  it('keeps cloud text unchanged and confirms the image and mask upload without translation', async () => {
    const { submit, submitJob } = await readyToSubmit()
    await dialog!.get('select').setValue('openai')
    vi.mocked(confirmDialog).mockResolvedValueOnce(false)
    await submit.trigger('click')
    await flushPromises()
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({ message: expect.stringContaining('将上传当前原图、所绘蒙版') }))
    expect(platform.prepareLocalPrompt).not.toHaveBeenCalled()
    expect(submitJob).not.toHaveBeenCalled()
  })
})

describe('InpaintDialog result preview', () => {
  it('opens the composed result in the existing unified lightbox through a native focusable button', async () => {
    const preview = await generatePreview()
    expect(preview.element.tagName).toBe('BUTTON')
    expect(preview.attributes('type')).toBe('button')
    expect(preview.attributes('tabindex')).not.toBe('-1')
    expect(preview.get('img').attributes('src')).toBe(COMPOSITE_URL)
    ;(preview.element as HTMLButtonElement).focus()
    expect(document.activeElement).toBe(preview.element)
    // 原生 button 统一处理鼠标、Enter、Space 激活后的 click，不另造键盘角色。
    await preview.trigger('click')
    await flushPromises()
    expect(lightboxState.open).toBe(true)
    expect(lightboxState.src).toBe(COMPOSITE_URL)
    expect(lightboxState.src).not.toBe('/raw-generated.png')
    expect(lightboxState.label).toBe('灯笼角色 · 局部重绘结果')
    expect(viewer!.find('[aria-label="查看图片"]').exists()).toBe(true)
  })

  it('keeps the inpaint dialog and its tools untouched while the viewer is on top', async () => {
    const preview = await generatePreview()
    ;(preview.element as HTMLButtonElement).focus()
    await preview.trigger('click')
    await flushPromises()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'e' }))
    await flushPromises()
    expect(dialog!.get('[title="涂抹（B）"]').attributes('aria-pressed')).toBe('true')

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
    await flushPromises()
    expect(lightboxState.open).toBe(false)
    expect(dialog!.emitted('update:open')).toBeUndefined()
    expect(dialog!.find('canvas').exists()).toBe(true)
    expect(document.activeElement).toBe(preview.element)
    expect(document.body.style.overflow).toBe('hidden')

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'e' }))
    await flushPromises()
    expect(dialog!.get('[title="擦除（E）"]').attributes('aria-pressed')).toBe('true')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    expect(dialog!.emitted('update:open')).toEqual([[false]])
  })
})
