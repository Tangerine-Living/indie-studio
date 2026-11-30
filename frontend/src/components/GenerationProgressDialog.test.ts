import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { VueWrapper } from '@vue/test-utils'
import type { AIJob } from '../domain/types'
import { useAppStore } from '../stores/app'
import { modalStack } from '../lib/modalStack'
import GenerationProgressDialog from './GenerationProgressDialog.vue'

const mocks = vi.hoisted(() => ({ cancelAIJob: vi.fn() }))

vi.mock('../platform', () => ({ platform: { cancelAIJob: mocks.cancelAIJob } }))

const NOW = '2026-11-28T10:00:00Z'

function job(overrides: Partial<AIJob> = {}): AIJob {
  return {
    id: 'job-1',
    provider: 'comfyui',
    state: 'running',
    progress: 42,
    stage: '采样中',
    prompt: '延伸海岸',
    negativePrompt: '',
    width: 2048,
    height: 1536,
    count: 1,
    seed: 1,
    assetType: 'tile',
    name: '海岸',
    images: [],
    createdAt: NOW,
    updatedAt: NOW,
    ...overrides,
  }
}

let pinia: ReturnType<typeof createPinia>
let wrapper: VueWrapper | null = null
let opener: HTMLButtonElement | null = null

function mountDialog(open = true) {
  wrapper = mount(GenerationProgressDialog, {
    props: { open, jobs: useAppStore().aiJobs },
    attachTo: document.body,
    global: { plugins: [pinia], stubs: { teleport: true } },
  })
  return wrapper
}

beforeEach(() => {
  pinia = createPinia()
  setActivePinia(pinia)
  mocks.cancelAIJob.mockReset()
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  opener?.remove()
  opener = null
  document.body.innerHTML = ''
  modalStack.value = []
})

describe('GenerationProgressDialog', () => {
  it('lists state, model, stage and errors, with progress only for ComfyUI', () => {
    const store = useAppStore()
    store.aiJobs = [
      job({
        id: 'job-comfy',
        state: 'running',
        progress: 42,
        model: 'sd15-checkpoint.safetensors',
        mapPurpose: 'stitch',
        stitchBlockId: 'block-east',
      }),
      job({
        id: 'job-cloud',
        provider: 'openai',
        state: 'running',
        progress: 17,
        stage: '等待云端图像',
      }),
      job({
        id: 'job-error',
        state: 'failed',
        progress: 0,
        mapPurpose: 'outpaint',
        error: '旧版扩边缺少方向，不能采用',
      }),
    ]

    mountDialog()

    const comfy = wrapper!.find('[data-job-id="job-comfy"]')
    expect(comfy.text()).toContain('地图拼接')
    expect(comfy.text()).toContain('sd15-checkpoint.safetensors')
    expect(comfy.text()).toContain('生成中')
    expect(comfy.find('progress').exists()).toBe(true)
    expect(comfy.text()).toContain('42%')

    // 云端没有真实百分比：只显示阶段，不伪造 17%。
    const cloud = wrapper!.find('[data-job-id="job-cloud"]')
    expect(cloud.text()).toContain('等待云端图像')
    expect(cloud.find('progress').exists()).toBe(false)
    expect(cloud.text()).not.toContain('17%')

    const failed = wrapper!.find('[data-job-id="job-error"]')
    expect(failed.text()).toContain('失败')
    expect(failed.text()).toContain('旧版扩边缺少方向，不能采用')
    expect(failed.find('[role="alert"]').exists()).toBe(true)
    expect(failed.text()).toContain('种子')
  })

  it('cancels only the selected job and leaves the route on maps', async () => {
    const store = useAppStore()
    const queued = job({ id: 'job-cancel', state: 'queued', progress: 0, stage: '排队中' })
    store.aiJobs = [queued, job({ id: 'job-keep', state: 'running', progress: 10 })]
    store.route = 'maps'
    mocks.cancelAIJob.mockResolvedValue({
      ...queued,
      state: 'canceled',
      progress: 0,
      stage: '已取消',
    })

    mountDialog()
    const row = wrapper!.find('[data-job-id="job-cancel"]')
    await row.findAll('button').find((b) => b.attributes('title')?.includes('取消任务'))!.trigger('click')
    await flushPromises()

    expect(mocks.cancelAIJob).toHaveBeenCalledTimes(1)
    expect(mocks.cancelAIJob).toHaveBeenCalledWith('job-cancel')
    expect(store.aiJobs.find((item) => item.id === 'job-cancel')?.state).toBe('canceled')
    expect(store.aiJobs.find((item) => item.id === 'job-keep')?.state).toBe('running')
    expect(store.route).toBe('maps')
    // 取消任务不等于关闭窗口。
    expect(wrapper!.emitted('update:open')).toBeUndefined()
  })

  it('returns to the map on an explicit result action and closes the window', async () => {
    const store = useAppStore()
    store.aiJobs = [
      job({
        id: 'job-map',
        state: 'done',
        progress: 100,
        mapId: 'map-coast',
        mapPurpose: 'stitch',
        stitchWorkspaceId: 'ws-1',
        stitchBlockId: 'block-east',
        stitchRevision: 3,
        images: [{ index: 0, file: 'out.png', url: 'data:image/png;base64,AA', width: 1, height: 1 }],
      }),
    ]
    store.route = 'maps'

    mountDialog()
    await wrapper!.find('[data-job-id="job-map"]').findAll('button').find((b) => b.text().includes('返回地图'))!.trigger('click')
    await flushPromises()

    expect(store.consumeFocus('map')).toBe('map-coast')
    expect(store.route).toBe('maps')
    expect(wrapper!.emitted('update:open')?.at(-1)).toEqual([false])
    expect(wrapper!.find('[data-job-id="job-map"] img').exists()).toBe(true)
  })

  it('offers an explicit generate route for non-map results, never automatically', async () => {
    const store = useAppStore()
    store.aiJobs = [
      job({
        id: 'job-sprite',
        state: 'done',
        progress: 100,
        assetType: 'sprite',
        images: [{ index: 0, file: 'out.png', url: 'data:image/png;base64,AA', width: 1, height: 1 }],
      }),
    ]
    store.route = 'maps'

    mountDialog()
    expect(store.route).toBe('maps')
    const row = wrapper!.find('[data-job-id="job-sprite"]')
    expect(row.text()).toContain('在生成台查看')
    await row.findAll('button').find((b) => b.text().includes('在生成台查看'))!.trigger('click')
    await flushPromises()

    expect(store.route).toBe('generate')
    expect(wrapper!.emitted('update:open')?.at(-1)).toEqual([false])
  })

  it('does not print the prompt twice when the task has no separate name', () => {
    const store = useAppStore()
    store.aiJobs = [
      job({
        id: 'job-noname',
        name: '',
        prompt: '像素风游戏特效序列 4 帧，横向等距排列',
        state: 'done',
        progress: 100,
        images: [{ index: 0, file: 'out.png', url: 'data:image/png;base64,AA', width: 1, height: 1 }],
      }),
    ]

    mountDialog()
    const row = wrapper!.find('[data-job-id="job-noname"]')
    expect(row.text().split('像素风游戏特效序列 4 帧，横向等距排列').length - 1).toBe(1)
  })

  it('shows the prompt line when the task name differs from the prompt', () => {
    const store = useAppStore()
    store.aiJobs = [job({ id: 'job-named', name: '港口特效', prompt: '像素风海浪四帧' })]

    mountDialog()
    const row = wrapper!.find('[data-job-id="job-named"]')
    expect(row.text()).toContain('港口特效')
    expect(row.text()).toContain('像素风海浪四帧')
  })

  it('focuses the top dialog and restores the previous focus when it closes', async () => {
    opener = document.createElement('button')
    opener.textContent = '打开进度'
    document.body.appendChild(opener)
    opener.focus()
    expect(document.activeElement).toBe(opener)

    mountDialog()
    await flushPromises()
    await Promise.resolve()
    const panel = wrapper!.find('[role="dialog"]')
    expect(document.activeElement).toBe(panel.element)

    await wrapper!.setProps({ open: false })
    await flushPromises()
    expect(document.activeElement).toBe(opener)
  })
})