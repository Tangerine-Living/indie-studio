import { afterEach, describe, expect, it, vi } from 'vitest'
import { createWailsPlatform } from './wails'
import type { AIJob, AIJobRequest } from '../domain/types'

/**
 * These fixtures mirror the JSON the Go bindings return. The desktop adapter
 * parses every Submit/List/Event payload through Zod, so any field missing from
 * the schema is silently stripped before the store sees it.
 */
const JOB_ID = 'job-7f3a'
const CREATED = '2026-11-28T10:00:00Z'
const UPDATED = '2026-11-28T10:01:00Z'

function backendJob(overrides: Partial<Record<string, unknown>> = {}): Record<string, unknown> {
  return {
    id: JOB_ID,
    provider: 'comfyui',
    state: 'running',
    progress: 42,
    stage: '采样中',
    model: 'sd15-checkpoint.safetensors',
    prompt: '把右侧海岸延伸出去',
    negativePrompt: '文字, 黑边',
    width: 2048,
    height: 1536,
    count: 1,
    seed: 11,
    assetType: 'tile',
    name: '海岸扩边',
    mapId: 'map-coast',
    mapPurpose: 'outpaint',
    mapTop: 128,
    mapRight: 256,
    mapBottom: 64,
    mapLeft: 512,
    stitchWorkspaceId: 'ws-coast-1',
    stitchBlockId: 'block-east-2',
    stitchRevision: 7,
    images: [],
    createdAt: CREATED,
    updatedAt: UPDATED,
    ...overrides,
  }
}

const request: AIJobRequest = {
  provider: 'comfyui',
  prompt: '把右侧海岸延伸出去',
  negativePrompt: '文字, 黑边',
  width: 2048,
  height: 1536,
  count: 1,
  seed: 11,
  assetType: 'tile',
  name: '海岸扩边',
  mapId: 'map-coast',
  mapPurpose: 'stitch',
  mapTop: 128,
  mapRight: 256,
  mapBottom: 64,
  mapLeft: 512,
  stitchWorkspaceId: 'ws-coast-1',
  stitchBlockId: 'block-east-2',
  stitchRevision: 7,
}

function installBindings(job: Record<string, unknown> = backendJob()) {
  const submit = vi.fn(async () => job)
  const list = vi.fn(async () => [job])
  Object.defineProperty(window, 'go', {
    configurable: true,
    value: { main: { App: { SubmitAIJob: submit, ListAIJobs: list } } },
  })
  return { submit, list }
}

function installRuntime() {
  let push: ((payload: unknown) => void) | null = null
  Object.defineProperty(window, 'runtime', {
    configurable: true,
    value: {
      EventsOn(event: string, callback: (...args: unknown[]) => void) {
        if (event === 'ai:jobs') push = (payload) => callback(payload)
        return () => {}
      },
    },
  })
  return (payload: unknown) => {
    expect(push).not.toBeNull()
    push!(payload)
  }
}

function expectOutpaintContext(job: AIJob) {
  expect(job.model).toBe('sd15-checkpoint.safetensors')
  expect(job.mapId).toBe('map-coast')
  // The original desktop bug zeroed all four edges before the store saw them.
  expect([job.mapTop, job.mapRight, job.mapBottom, job.mapLeft]).toEqual([128, 256, 64, 512])
  expect(job.stitchWorkspaceId).toBe('ws-coast-1')
  expect(job.stitchBlockId).toBe('block-east-2')
  expect(job.stitchRevision).toBe(7)
}

afterEach(() => {
  delete (window as { go?: unknown }).go
  delete (window as { runtime?: unknown }).runtime
})

describe('wails AI job adapter', () => {
  it('preserves the optional reference image and weight across submit, list and events', async () => {
    // 文生图的参考图必须跨平台边界保留，否则桌面端会静默变成纯文字生成。
    const raw = backendJob({
      mode: 'generate',
      mapPurpose: undefined,
      referenceImage: 'data:image/png;base64,AA==',
      referenceWeight: 0.43,
    })
    const { submit } = installBindings(raw)
    const push = installRuntime()
    const platform = createWailsPlatform()
    const referenceRequest: AIJobRequest = {
      ...request,
      mode: 'generate',
      referenceImage: 'data:image/png;base64,AA==',
      referenceWeight: 0.43,
    }
    expect(await platform.submitAIJob(referenceRequest)).toMatchObject({
      referenceImage: 'data:image/png;base64,AA==',
      referenceWeight: 0.43,
    })
    expect(submit).toHaveBeenCalledWith(referenceRequest)
    expect((await platform.listAIJobs())[0]).toMatchObject({
      referenceImage: 'data:image/png;base64,AA==',
      referenceWeight: 0.43,
    })
    const receive = vi.fn()
    const off = platform.onAIJobs(receive)
    push([raw])
    expect(receive.mock.calls[0]![0][0]).toMatchObject({ referenceWeight: 0.43 })
    off()
  })

  it('keeps map context, model and stitch correlation when submitting', async () => {
    const { submit } = installBindings()
    const job = await createWailsPlatform().submitAIJob(request)
    expect(submit).toHaveBeenCalledWith(request)
    expect(job.mapPurpose).toBe('outpaint')
    expectOutpaintContext(job)
  })

  it('keeps nonzero outpaint edges and the stitch purpose when listing', async () => {
    installBindings(backendJob({ mapPurpose: 'stitch' }))
    const [job] = await createWailsPlatform().listAIJobs()
    expect(job).toBeDefined()
    expectOutpaintContext(job!)
    expect(job!.mapPurpose).toBe('stitch')
  })

  it('keeps the same metadata in ai:jobs event payloads', async () => {
    installBindings()
    const push = installRuntime()
    const platform = createWailsPlatform()
    const received: AIJob[] = []
    const off = platform.onAIJobs((jobs) => received.push(...jobs))

    push([backendJob()])
    off()

    expect(received).toHaveLength(1)
    expect(received[0]!.mapPurpose).toBe('outpaint')
    expectOutpaintContext(received[0]!)
  })

  it('leaves legacy jobs without map context missing instead of guessing zeros', async () => {
    const legacy = backendJob()
    for (const key of [
      'model',
      'mapId',
      'mapPurpose',
      'mapTop',
      'mapRight',
      'mapBottom',
      'mapLeft',
      'stitchWorkspaceId',
      'stitchBlockId',
      'stitchRevision',
    ]) {
      delete legacy[key]
    }
    installBindings(legacy)
    const [job] = await createWailsPlatform().listAIJobs()
    expect(job!.mapId).toBeUndefined()
    expect(job!.mapPurpose).toBeUndefined()
    expect(job!.mapTop).toBeUndefined()
    expect(job!.mapRight).toBeUndefined()
    expect(job!.mapBottom).toBeUndefined()
    expect(job!.mapLeft).toBeUndefined()
    expect(job!.stitchWorkspaceId).toBeUndefined()
    expect(job!.stitchBlockId).toBeUndefined()
    expect(job!.stitchRevision).toBeUndefined()
    expect(job!.model).toBeUndefined()
  })
})