import { flushPromises, mount, TeleportStub } from '@vue/test-utils'
import type { VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { closeLightbox, lightboxState, openLightbox } from '../lib/lightbox'
import { modalStack } from '../lib/modalStack'
import AppModal from './AppModal.vue'
import ImageLightbox from './ImageLightbox.vue'

let wrapper: VueWrapper | null = null
let modal: VueWrapper | null = null
let viewportWidth = 848
let viewportHeight = 648
let notifyResize: (() => void) | null = null
const disconnect = vi.fn()

async function showImage(width = 128, height = 64, options = {}) {
  openLightbox('image.png', '像素素材', options)
  await flushPromises()
  const image = wrapper!.get('img')
  Object.defineProperties(image.element, {
    naturalWidth: { configurable: true, value: width },
    naturalHeight: { configurable: true, value: height },
  })
  await image.trigger('load')
  await flushPromises()
  return image.element as HTMLImageElement
}

function resize(width: number, height: number) {
  viewportWidth = width
  viewportHeight = height
  notifyResize?.()
}

beforeEach(() => {
  closeLightbox()
  modalStack.value = []
  viewportWidth = 848
  viewportHeight = 648
  notifyResize = null
  disconnect.mockClear()
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => viewportWidth)
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockImplementation(() => viewportHeight)
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { notifyResize = callback }
    observe() {}
    disconnect = disconnect
  })
  wrapper = mount(ImageLightbox, { attachTo: document.body, global: { stubs: { Teleport: TeleportStub } } })
})

afterEach(() => {
  wrapper?.unmount()
  modal?.unmount()
  wrapper = null
  modal = null
  closeLightbox()
  modalStack.value = []
  document.body.innerHTML = ''
  document.body.style.overflow = ''
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('ImageLightbox viewport fitting', () => {
  it.each([
    [128, 64, '800px', '400px'],
    [4000, 1000, '800px', '200px'],
    [1600, 2400, '400px', '600px'],
  ])('fits %s × %s into both available dimensions, including upscaling', async (width, height, expectedWidth, expectedHeight) => {
    const image = await showImage(width, height)
    expect(image.style.width).toBe(expectedWidth)
    expect(image.style.height).toBe(expectedHeight)
    expect(image.style.imageRendering).toBe('pixelated')
    expect(image.classList.contains('max-w-none')).toBe(true)
    expect(wrapper!.text()).toContain('适应')
  })

  it('refits on viewport resize, but keeps 100% at true 1:1 until fit is selected', async () => {
    const image = await showImage()
    resize(448, 348)
    await flushPromises()
    expect(image.style.width).toBe('400px')
    expect(image.style.height).toBe('200px')

    await wrapper!.get('[title="原尺寸（100%）"]').trigger('click')
    expect(image.style.width).toBe('128px')
    expect(image.style.height).toBe('64px')
    resize(1248, 948)
    await flushPromises()
    expect(image.style.width).toBe('128px')
    expect(image.style.height).toBe('64px')

    await wrapper!.get('[title="适应窗口"]').trigger('click')
    expect(image.style.width).toBe('1200px')
    expect(image.style.height).toBe('600px')
    resize(648, 448)
    await flushPromises()
    expect(image.style.width).toBe('600px')
    expect(image.style.height).toBe('300px')
  })

  it('zooms from a downscaled fit without jumping to 1:1, and can still show large originals at 100%', async () => {
    const image = await showImage(4000, 2000)
    await wrapper!.get('[title="放大"]').trigger('click')
    expect(image.style.width).toBe('1000px')
    expect(image.style.height).toBe('500px')
    await wrapper!.get('[title="缩小"]').trigger('click')
    expect(image.style.width).toBe('800px')
    await wrapper!.get('[title="原尺寸（100%）"]').trigger('click')
    expect(image.style.width).toBe('4000px')
    expect(image.style.height).toBe('2000px')
  })

  it('uses the measured animation viewport, including its playback controls', async () => {
    viewportHeight = 600
    const image = await showImage(64, 128, { frames: ['image.png', 'frame-2.png'] })
    expect(image.style.width).toBe('276px')
    expect(image.style.height).toBe('552px')
    resize(848, 400)
    await flushPromises()
    expect(image.style.width).toBe('176px')
    expect(image.style.height).toBe('352px')
  })

  it('zooms relative to fit in either direction and keeps wheel and drag interaction', async () => {
    const image = await showImage(16, 8)
    expect(image.style.width).toBe('800px') // 初始 50×，不被旧的 8× 上限压小。
    await wrapper!.get('[title="放大"]').trigger('click')
    expect(image.style.width).toBe('1000px')
    await wrapper!.get('[title="缩小"]').trigger('click')
    expect(image.style.width).toBe('800px')
    const viewport = wrapper!.get('.cursor-grab')
    await viewport.trigger('wheel', { deltaY: 1 })
    expect(image.style.width).toBe('640px')
    await viewport.trigger('wheel', { deltaY: -1 })
    expect(image.style.width).toBe('800px')

    await wrapper!.get('[title="原尺寸（100%）"]').trigger('click')
    await wrapper!.get('[title="缩小"]').trigger('click')
    expect(image.style.width).toBe('12.8px')
    await wrapper!.get('[title="适应窗口"]').trigger('click')
    await wrapper!.get('[title="放大"]').trigger('click')
    await wrapper!.get('[title="放大"]').trigger('click')
    await wrapper!.get('[title="放大"]').trigger('click')
    expect(parseFloat(image.style.width)).toBeGreaterThan(viewportWidth)
    expect(parseFloat(image.style.height)).toBeGreaterThan(viewportHeight)
    const element = viewport.element as HTMLElement
    element.setPointerCapture = vi.fn()
    element.scrollLeft = 180
    element.scrollTop = 100
    await wrapper!.get('img').trigger('pointerdown', { button: 0, clientX: 100, clientY: 100, pointerId: 1 })
    await viewport.trigger('pointermove', { clientX: 60, clientY: 80 })
    await viewport.trigger('pointerup')
    expect(element.scrollLeft).toBe(220)
    expect(element.scrollTop).toBe(120)
    expect(lightboxState.open).toBe(true)
  })

  it('starts in fit mode again after reopening or replacing the displayed source', async () => {
    await showImage()
    await wrapper!.get('[title="原尺寸（100%）"]').trigger('click')
    closeLightbox()
    await flushPromises()
    const image = await showImage()
    expect(image.style.width).toBe('800px')
    await wrapper!.get('[title="原尺寸（100%）"]').trigger('click')
    openLightbox('replacement.png', '另一张图')
    await flushPromises()
    await wrapper!.get('img').trigger('load')
    expect(image.style.width).toBe('800px')
  })

  it('measures window resize when ResizeObserver is unavailable and cleans up on close', async () => {
    vi.unstubAllGlobals()
    const image = await showImage()
    viewportWidth = 448
    viewportHeight = 348
    window.dispatchEvent(new Event('resize'))
    await flushPromises()
    expect(image.style.width).toBe('400px')
    closeLightbox()
    await flushPromises()
    expect(modalStack.value).toHaveLength(0)
    expect(document.body.style.overflow).toBe('')
  })
})

describe('ImageLightbox modal layering', () => {
  it('closes only the top viewer on Escape, traps Tab and restores the preview focus', async () => {
    modal = mount(AppModal, {
      attachTo: document.body,
      props: { open: true, title: '局部重绘' },
      slots: { default: '<button type="button">结果预览</button>' },
      global: { stubs: { Teleport: TeleportStub } },
    })
    await flushPromises()
    const preview = modal.get('button:last-child')
    ;(preview.element as HTMLButtonElement).focus()
    await showImage()
    expect(modalStack.value).toHaveLength(2)
    expect(document.activeElement).toBe(wrapper!.get('[role="dialog"]').element)
    expect(Number((wrapper!.get('[role="dialog"]').element as HTMLElement).style.zIndex)).toBeGreaterThan(
      Number((modal.get('[role="dialog"]').element as HTMLElement).style.zIndex),
    )

    const buttons = wrapper!.findAll('button')
    const first = buttons[0]!
    const last = buttons.at(-1)!
    ;(last.element as HTMLElement).focus()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }))
    expect(document.activeElement).toBe(first.element)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, cancelable: true }))
    expect(document.activeElement).toBe(last.element)

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
    await flushPromises()
    expect(lightboxState.open).toBe(false)
    expect(modal.emitted('update:open')).toBeUndefined()
    expect(modalStack.value).toHaveLength(1)
    expect(document.body.style.overflow).toBe('hidden')
    expect(document.activeElement).toBe(preview.element)
    expect(disconnect).toHaveBeenCalled()

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    expect(modal.emitted('update:open')).toEqual([[false]])
  })
})
