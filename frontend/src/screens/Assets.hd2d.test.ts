import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Assets from './Assets.vue'
import AppModal from '../components/AppModal.vue'
import { ASSET_STYLES, applyAssetStyle } from '../lib/assetStyles'
import { clearViewState } from '../lib/viewState'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import i18n from '../i18n'
import type { PostProcessOptions, PostProcessPreview } from '../domain/types'

let wrapper: VueWrapper | null = null
beforeEach(() => clearViewState())
afterEach(() => { wrapper?.unmount(); wrapper = null; vi.restoreAllMocks() })
const hd2d = ASSET_STYLES.find((style) => style.id === 'hd2d')!

async function setup(explicit = true, large = false) {
  const pinia = createPinia()
  const store = useAppStore(pinia)
  await store.boot()
  await store.openProject(store.recent[0]!.path)
  const asset = store.assets[0]!
  asset.type = 'sprite'
  asset.animation = undefined
  if (large) asset.dimensions = { w: 512, h: 384 }
  store.patchSettings({ styleGuide: explicit
    ? applyAssetStyle(store.session!.project.settings.styleGuide, hd2d)
    : { ...store.session!.project.settings.styleGuide, stylePrompt: '', styleId: undefined } })
  vi.spyOn(platform, 'assetSource').mockResolvedValue({
    url: 'current.png', file: 'current.png',
    native: { url: 'native.png', width: 1024, height: 768, file: 'native.png', hash: 'native-hash' },
  })
  const preview = vi.spyOn(platform, 'previewPostProcess').mockImplementation(async (_id, options) => ({
    image: 'result.png', light: '', dark: '', source: options.source, sourceHash: 'source-hash', inputVersion: asset.currentVersion,
    width: options.width || (large ? 512 : 32), height: options.height || (large ? 384 : 32), colors: ['#112233'],
    grid: { scale: 1, offsetX: 0, offsetY: 0, confidence: 1 }, seam: { leftRight: 0, topBottom: 0 },
    stats: { semiAlpha: 0, deadBlackPct: 0 }, sourceStats: { colors: 1 },
    backdrops: { lightShare: 1, darkShare: 1 },
  } as PostProcessPreview))
  function mountAssets() { wrapper = mount(Assets, { global: { plugins: [pinia, i18n], stubs: { teleport: true } } }) }
  mountAssets()
  await flushPromises()
  await wrapper!.findAll('button').find((button) => button.classes().includes('group') && button.text().includes(asset.name))!.trigger('click')
  await flushPromises()
  return { store, asset, pinia, preview, mountAssets }
}
function postModal() { return wrapper!.findAllComponents(AppModal).find((modal) => modal.props('title') === '像素完美处理')! }
async function open(source: 'current' | 'native' = 'current') {
  const button = wrapper!.findAll('button').find((item) => source === 'native'
    ? item.text().includes('从生成原图重新像素化')
    : item.text().trim() === '像素化')!
  expect(button).toBeTruthy()
  await button.trigger('click'); await flushPromises()
}
async function close() { postModal().vm.$emit('update:open', false); await flushPromises() }
async function clickPost(label: string) { await postModal().findAll('button').find((button) => button.text().trim() === label)!.trigger('click'); await flushPromises() }
function lastOptions(preview: ReturnType<typeof vi.spyOn>) { return preview.mock.calls.at(-1)![1] as PostProcessOptions }
function labelControl(text: string, selector = 'input') { return postModal().findAll('label').find((label) => label.text().includes(text))!.find(selector) }

describe('Assets HD2D recommendations and session drafts', () => {
  it('opens with current-project recommendations and uses the same defaults on restore, without overwriting user edits during preview/style changes', async () => {
    const { store, preview } = await setup()
    await open()
    expect(lastOptions(preview)).toMatchObject({ source: 'current', maxColors: 40, colors: [], cleanup: false, outline: false, trim: false, dither: 'none' })
    expect(postModal().text()).toContain('当前项目的 HD-2D 推荐')
    expect(postModal().text()).toContain('固定调色板可能限制')
    await labelControl('颜色数').setValue(51)
    await labelControl('去杂点').setValue(true)
    store.patchSettings({ styleGuide: { ...store.session!.project.settings.styleGuide, maxColors: 48, outline: '1px-dark' } })
    await clickPost('重新预览')
    expect(lastOptions(preview)).toMatchObject({ maxColors: 51, cleanup: true, outline: false })
    await close(); await open()
    expect(lastOptions(preview)).toMatchObject({ maxColors: 51, cleanup: true, outline: false })
    await clickPost('推荐设置')
    expect(lastOptions(preview)).toMatchObject({ maxColors: 48, cleanup: false, outline: true })
    await labelControl('调色板', 'select').setValue('palette')
    await clickPost('重新预览')
    expect(lastOptions(preview).colors.length).toBeGreaterThan(0)
  })

  it('retains same-source drafts through unmount, isolates source drafts, and never applies native 128px fallback', async () => {
    const { preview, mountAssets } = await setup(true, true)
    await open('native')
    expect(preview).toHaveBeenCalledTimes(1)
    expect(lastOptions(preview)).toMatchObject({ source: 'native', width: 512, height: 384 })
    await labelControl('目标宽').setValue(300)
    await labelControl('颜色数').setValue(52)
    await close()
    await open('current')
    expect(lastOptions(preview)).toMatchObject({ source: 'current', maxColors: 40, width: 128, height: 96 })
    await labelControl('颜色数').setValue(33)
    await close()
    wrapper!.unmount(); wrapper = null
    mountAssets(); await flushPromises()
    await open('native')
    expect(lastOptions(preview)).toMatchObject({ source: 'native', maxColors: 52, width: 300, height: 384 })
    await postModal().find('select[aria-label="像素化处理来源"]').setValue('current')
    await clickPost('重新预览')
    expect(lastOptions(preview)).toMatchObject({ source: 'current', maxColors: 33 })
    await postModal().find('select[aria-label="像素化处理来源"]').setValue('native')
    await clickPost('重新预览')
    expect(lastOptions(preview)).toMatchObject({ source: 'native', maxColors: 52, width: 300 })
  })

  it('does not reuse a draft for another version or project with the same asset id', async () => {
    const { store, asset, preview } = await setup()
    await open()
    await labelControl('颜色数').setValue(55)
    await close()
    store.assets = store.assets.map((item) => item.id === asset.id ? { ...item, currentVersion: 'another-version' } : item)
    await flushPromises(); await open()
    expect(lastOptions(preview).maxColors).toBe(40)
    await labelControl('颜色数').setValue(56)
    await close()
    store.session = { ...store.session!, path: `${store.session!.path}-other`, project: { ...store.session!.project, id: 'other-project' } }
    await flushPromises(); await open()
    expect(lastOptions(preview).maxColors).toBe(40)
  })

  it('keeps ordinary defaults unchanged and clearly warns about unsupported tinted outline', async () => {
    const { store, preview } = await setup(false)
    await open()
    expect(lastOptions(preview)).toMatchObject({ cleanup: true, outline: true, trim: false, dither: 'none' })
    expect(lastOptions(preview).colors.length).toBeGreaterThan(0)
    expect(postModal().text()).not.toContain('当前项目的 HD-2D 推荐')
    await close()
    store.patchSettings({ styleGuide: { ...applyAssetStyle(store.session!.project.settings.styleGuide, hd2d), outline: 'tinted' } })
    await open()
    await clickPost('推荐设置')
    expect(lastOptions(preview).outline).toBe(false)
    expect(postModal().text()).toContain('不受像素化工具支持')
  })
})
