import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import type { AIJobRequest, GameMap } from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from './app'

vi.mock('../platform', async () => {
  const { createMockPlatform } = await import('../platform/mock/index')
  return { platform: createMockPlatform({ persist: false }) }
})

let store: ReturnType<typeof useAppStore>
let source: GameMap
let version: string

function request(map = source): AIJobRequest {
  return {
    provider: 'comfyui', mode: 'inpaint', prompt: '扩展地形', negativePrompt: '',
    baseImage: 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLbtAAAAABJRU5ErkJggg==',
    mask: 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLbtAAAAABJRU5ErkJggg==',
    width: (map.width + 2) * map.tileSize, height: (map.height + 2) * map.tileSize,
    count: 1, seed: 0, assetType: 'tile', name: '扩边回归', mapId: map.id,
    mapPurpose: 'outpaint', mapTop: 1, mapRight: 1, mapBottom: 1, mapLeft: 1,
  }
}

async function settle() {
  await vi.advanceTimersByTimeAsync(350)
  await store.refreshAIJobs()
  await nextTick()
}

async function completed() {
  const job = await store.submitOutpaintJob(request(), source, version)
  expect(job).not.toBeNull()
  await settle()
  expect(store.outpaintResult?.jobId).toBe(job!.id)
  return job!
}

beforeEach(async () => {
  vi.useFakeTimers()
  store = useAppStore(createPinia())
  await store.boot()
  expect(await store.createProject({
    parentDir: 'C:\\OutpaintTests', name: `case-${Math.random()}`, engine: 'godot',
    tileSize: 32, template: 'town-square', paletteId: 'default',
  })).toBe(true)
  source = (await store.openMap(store.maps[0]!.id))!
  version = await platform.getMapOutpaintVersion(source)
})

afterEach(async () => {
  vi.restoreAllMocks()
  await store.closeProject()
  store.$dispose()
  vi.clearAllTimers()
  vi.useRealTimers()
})

describe('outpaint lifecycle (mock state contract, not native tile matching)', () => {
  it('captures an immutable source and leaves the map untouched until adoption', async () => {
    const before = await platform.loadMap(source.id)
    const job = await store.submitOutpaintJob(request(), source, version)
    source.layers[0]!.tiles = []
    source.width += 4
    await settle()
    expect(store.outpaintResult?.sourceMap).toEqual(before)
    expect(await platform.loadMap(before.id)).toEqual(before)
    expect(store.outpaintResult?.sourceVersion).toBe(version)
    expect(await store.adoptOutpaint(job!.id)).toBe(before.name)
    const adopted = await platform.loadMap(before.id)
    expect(adopted.width).toBe(before.width + 2)
    expect(adopted.height).toBe(before.height + 2)
    expect(store.outpaintResult).toBeNull()
  })

  it('blocks another map both during generation and with a pending preview', async () => {
    const another = await platform.saveMap({ ...source, id: 'another-map', name: '另一张地图' })
    const anotherVersion = await platform.getMapOutpaintVersion(another)
    const first = await store.submitOutpaintJob(request(), source, version)
    expect(await store.submitOutpaintJob(request(another), another, anotherVersion)).toBeNull()
    await settle()
    await store.setRoute('assets')
    expect(await store.submitOutpaintJob(request(another), another, anotherVersion)).toBeNull()
    expect(store.outpaintResult?.jobId).toBe(first!.id)
    expect((await platform.loadMap(another.id)).width).toBe(another.width)
  })

  it('keeps the old preview when replacement submission fails', async () => {
    const first = await completed()
    vi.spyOn(platform, 'submitAIJob').mockRejectedValueOnce(new Error('submit failed'))
    expect(await store.submitOutpaintJob(request(), source, version, first.id)).toBeNull()
    expect(store.outpaintResult?.jobId).toBe(first.id)
    expect(store.outpaintPending).toEqual([])
    expect(store.outpaintSubmitting).toBe(false)
  })

  it('keeps the old preview until replacement success, and restores it on cancellation', async () => {
    const first = await completed()
    const replacement = await store.submitOutpaintJob(request(), source, version, first.id)
    expect(store.outpaintResult?.jobId).toBe(first.id)
    expect(await store.discardOutpaint(first.id)).toBe(false)
    await store.cancelAIJob(replacement!.id)
    await nextTick()
    expect(store.outpaintResult?.jobId).toBe(first.id)
    expect(store.error?.message).toContain('已保留上次预览')
    expect(store.outpaintPending).toEqual([])
    expect(await platform.loadMap(source.id)).toEqual(source)
  })

  it('replaces the old preview only after a successful new generation', async () => {
    const first = await completed()
    const replacement = await store.submitOutpaintJob(request(), source, version, first.id)
    expect(store.outpaintResult?.jobId).toBe(first.id)
    await settle()
    expect(store.outpaintResult?.jobId).toBe(replacement!.id)
    expect(store.aiJobs.some((job) => job.id === first.id)).toBe(false)
    expect(await platform.loadMap(source.id)).toEqual(source)
  })

  it('rejects a stale map before creating an adopted asset', async () => {
    const job = await completed()
    await platform.saveMap({ ...source, name: '生成后修改', updatedAt: source.updatedAt })
    const adopt = vi.spyOn(platform, 'adoptAIJobImage')
    expect(await store.adoptOutpaint(job.id)).toBeNull()
    expect(store.error?.code).toBe('MAP_OUTPAINT_STALE')
    expect(adopt).not.toHaveBeenCalled()
    expect(store.outpaintResult?.jobId).toBe(job.id)
    expect((await platform.loadMap(source.id)).name).toBe('生成后修改')
  })

  it('rejects stale submission without contacting generation', async () => {
    await platform.saveMap({ ...source, width: source.width + 1 })
    const submit = vi.spyOn(platform, 'submitAIJob')
    expect(await store.submitOutpaintJob(request(), source, version)).toBeNull()
    expect(submit).not.toHaveBeenCalled()
    expect(store.error?.code).toBe('MAP_OUTPAINT_STALE')
  })

  it('prevents double adoption and reuses the asset after an apply failure', async () => {
    const job = await completed()
    const adopt = vi.spyOn(platform, 'adoptAIJobImage')
    vi.spyOn(platform, 'applyMapOutpaintAtVersion').mockRejectedValueOnce(new Error('write failed'))
    expect(await store.adoptOutpaint(job.id)).toBeNull()
    expect(store.outpaintResult?.jobId).toBe(job.id)
    const results = await Promise.all([store.adoptOutpaint(job.id), store.adoptOutpaint(job.id)])
    expect(results.filter(Boolean)).toEqual([source.name])
    expect(adopt).toHaveBeenCalledTimes(1)
    expect((await platform.loadMap(source.id)).width).toBe(source.width + 2)
  })

  it('keeps the preview on failed deletion and leaves the map unchanged on discard', async () => {
    const job = await completed()
    vi.spyOn(platform, 'deleteAIJob').mockRejectedValueOnce(new Error('delete failed'))
    expect(await store.discardOutpaint(job.id)).toBe(false)
    expect(store.outpaintResult?.jobId).toBe(job.id)
    expect(await store.discardOutpaint(job.id)).toBe(true)
    expect(store.outpaintResult).toBeNull()
    expect(await platform.loadMap(source.id)).toEqual(source)
  })
})
