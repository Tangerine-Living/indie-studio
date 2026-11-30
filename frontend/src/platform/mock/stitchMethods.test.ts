import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { GameMap } from '../../domain/types'
import { parseMapStitch } from '../../maps/stitchTypes'
import { createMockPlatform } from './index'
import { loadDB } from './model'

/** Valid PNG fixtures using stored DEFLATE blocks (no Node-specific typings/dependencies).
 * Image completion is stubbed: this is not a browser decoder/pixel-parity test. */
function png(width: number, height: number): string {
  function concat(parts: Uint8Array[]): Uint8Array {
    const out = new Uint8Array(parts.reduce((n, part) => n + part.length, 0))
    let offset = 0
    for (const part of parts) { out.set(part, offset); offset += part.length }
    return out
  }
  function chunk(type: string, data: Uint8Array): Uint8Array {
    const body = concat([Uint8Array.from(type, (c) => c.charCodeAt(0)), data])
    let crc = 0xffffffff
    for (const byte of body) {
      crc ^= byte
      for (let bit = 0; bit < 8; bit++) crc = crc & 1 ? 0xedb88320 ^ (crc >>> 1) : crc >>> 1
    }
    const out = new Uint8Array(data.length + 12), view = new DataView(out.buffer)
    view.setUint32(0, data.length)
    out.set(body, 4)
    view.setUint32(data.length + 8, (crc ^ 0xffffffff) >>> 0)
    return out
  }
  const header = new Uint8Array(13), dimensions = new DataView(header.buffer)
  dimensions.setUint32(0, width); dimensions.setUint32(4, height)
  header[8] = 8; header[9] = 6
  const pixels = new Uint8Array((width * 4 + 1) * height)
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) pixels.set([70, 120, 160, 255], y * (width * 4 + 1) + 1 + x * 4)
  }
  const blocks = [new Uint8Array([0x78, 0x01])]
  for (let offset = 0; offset < pixels.length; offset += 65535) {
    const count = Math.min(65535, pixels.length - offset), block = new Uint8Array(5 + count)
    block[0] = offset + count === pixels.length ? 1 : 0
    const lengths = new DataView(block.buffer)
    lengths.setUint16(1, count, true); lengths.setUint16(3, count ^ 65535, true)
    block.set(pixels.subarray(offset, offset + count), 5); blocks.push(block)
  }
  let a = 1, b = 0
  for (const byte of pixels) { a = (a + byte) % 65521; b = (b + a) % 65521 }
  const adler = new Uint8Array(4)
  new DataView(adler.buffer).setUint32(0, ((b << 16) | a) >>> 0)
  blocks.push(adler)
  const bytes = concat([
    new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk('IHDR', header), chunk('IDAT', concat(blocks)), chunk('IEND', new Uint8Array()),
  ])
  return 'data:image/png;base64,' + btoa(Array.from(bytes, (byte) => String.fromCharCode(byte)).join(''))
}

const STORAGE_KEY = 'mock-stitch-reload-regression'

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('Image', class {
    naturalWidth = 0
    naturalHeight = 0
    onload: (() => void) | null = null
    onerror: (() => void) | null = null
    set src(url: string) {
      const bytes = Uint8Array.from(atob(url.split(',')[1]!), (c) => c.charCodeAt(0))
      const header = new DataView(bytes.buffer)
      this.naturalWidth = header.getUint32(16)
      this.naturalHeight = header.getUint32(20)
      this.onload?.()
    }
  })
})
afterEach(() => {
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  window.localStorage.removeItem(STORAGE_KEY)
})

async function fixture(persist = false, split = 4) {
  const platform = createMockPlatform({ persist, seedDemo: false, storageKey: STORAGE_KEY })
  const session = await platform.createProject({
    parentDir: 'C:\\StitchFixtures', name: 'Draft', engine: 'godot', tileSize: 16,
    template: 'blank', paletteId: 'default',
  })
  const source = await platform.saveMap({
    schemaVersion: 1, id: 'fixture-map', name: 'Fixture', width: 13, height: 10, tileSize: 16,
    tilesets: [], layers: [{ id: 'ground', name: 'Ground', type: 'ground', elevation: 0, visible: true, opacity: 1, tiles: [] }],
    objects: [], settings: { ySort: true, roofFade: true, heightStep: 16, ambient: '#8090a0' },
    createdAt: '', updatedAt: '',
  } satisfies GameMap)
  const centerPNG = png(208, 160)
  const ws = await platform.createMapStitch(source, centerPNG, split, 15, 15)
  return { platform, source, session, ws, centerPNG }
}

describe('mock stitching adapter', () => {
  it('restores AI settings, jobs and their exact stitch binding after browser reload', async () => {
    const { platform, source, ws } = await fixture(true)
    const settings = await platform.getAISettings()
    const savedSettings = await platform.saveAISettings({
      defaultProvider: 'openai', comfy: settings.comfy,
      openai: { ...settings.openai, model: 'fixture-image-model', editModel: 'fixture-edit-model', textModel: 'fixture-text-model' },
    })
    const block = ws.blocks[0]!
    const job = await platform.submitAIJob({
      provider: 'comfyui', prompt: 'fixture', negativePrompt: '', width: block.width,
      height: block.height, count: 1, seed: 7, assetType: 'tile', name: 'Fixture block',
      mapId: source.id, mapPurpose: 'stitch', stitchWorkspaceId: ws.id,
      stitchBlockId: block.id, stitchRevision: ws.revision,
    })
    const bound = await platform.updateMapStitch(source.id, ws.id, ws.revision, {
      action: 'bindJob', blockId: block.id, jobId: job.id, jobRevision: ws.revision,
    })
    // Simulate a result persisted while the stitching UI is not mounted.
    await vi.advanceTimersByTimeAsync(400)
    const jobs = await platform.listAIJobs()
    expect(jobs[0]?.state).toBe('done')
    expect(jobs[0]?.images).toHaveLength(1)
    const before = JSON.parse(window.localStorage.getItem(STORAGE_KEY)!)
    expect(loadDB(STORAGE_KEY, true).ai).toEqual(before.ai)

    const reloaded = createMockPlatform({ persist: true, seedDemo: false, storageKey: STORAGE_KEY })
    expect(await reloaded.getAISettings()).toEqual(savedSettings)
    expect(await reloaded.listAIJobs()).toEqual(jobs)
    const recovered = parseMapStitch(await reloaded.getMapStitch(source.id))
    expect(recovered).toEqual(bound)
    expect(recovered.blocks[0]).toMatchObject({ jobId: job.id, jobRevision: ws.revision })
    expect((await reloaded.listAIJobs())[0]).toMatchObject({
      mapId: source.id, mapPurpose: 'stitch', stitchWorkspaceId: ws.id,
      stitchBlockId: block.id, stitchRevision: ws.revision,
    })
    const uploaded = await reloaded.updateMapStitch(source.id, ws.id, recovered.revision, {
      action: 'upload', blockId: block.id, imageDataURL: png(block.width, block.height),
      jobId: job.id, jobRevision: ws.revision,
    })
    expect(uploaded.blocks[0]?.hasCandidate).toBe(true)
    expect(uploaded.blocks[0]?.jobId).toBeUndefined()
  })

  it('uses shared tile-aligned boundaries for a rectangular twelve-slot layout', async () => {
    const { ws } = await fixture(false, 12)
    expect(parseMapStitch(ws).blocks).toHaveLength(12)
    expect(ws.blocks.slice(0, 3).map(({ x, y, width, height }) => ({ x, y, width, height }))).toEqual([
      { x: 0, y: -64, width: 80, height: 80 },
      { x: 48, y: -64, width: 96, height: 80 },
      { x: 112, y: -64, width: 96, height: 80 },
    ])
    for (const b of ws.blocks) {
      for (const value of [b.x, b.y, b.width, b.height]) expect(Math.abs(value % 16)).toBe(0)
    }
  })

  it('keeps accepted images while replacing candidates and rejects destructive layout changes', async () => {
    const { platform, source, ws, centerPNG } = await fixture(true)
    const block = ws.blocks[0]!, image = png(block.width, block.height)
    let next = await platform.updateMapStitch(source.id, ws.id, ws.revision, { action: 'upload', blockId: block.id, imageDataURL: image })
    expect(next.blocks[0]).toMatchObject({ hasImage: false, hasCandidate: true })
    await expect(platform.updateMapStitch(source.id, ws.id, next.revision, { action: 'layout', split: 8, overlapX: 15, overlapY: 15 })).rejects.toMatchObject({ code: 'MAP_STITCH_LAYOUT' })
    next = await platform.updateMapStitch(source.id, ws.id, next.revision, { action: 'confirm', blockId: block.id })
    next = await platform.updateMapStitch(source.id, ws.id, next.revision, { action: 'upload', blockId: block.id, imageDataURL: image })
    next = await platform.updateMapStitch(source.id, ws.id, next.revision, { action: 'discardCandidate', blockId: block.id })
    expect(next.blocks[0]).toMatchObject({ hasImage: true, hasCandidate: false })
    const stored = Object.values(loadDB(STORAGE_KEY, true).projects)[0]!.stitchWorkspaces![source.id]!
    expect(stored.centerPNG).toBe(centerPNG)
    expect(stored.images[block.id]?.accepted).toBe(image)
    expect(stored.images[block.id]?.candidate).toBeUndefined()
  })

  it('requires exact job identity/revision, clears binding atomically and rejects late uploads', async () => {
    const { platform, source, ws } = await fixture()
    const block = ws.blocks[0]!, update = { action: 'upload' as const, blockId: block.id, imageDataURL: png(block.width, block.height), jobId: 'fixture-job', jobRevision: ws.revision }
    let next = await platform.updateMapStitch(source.id, ws.id, ws.revision, { action: 'bindJob', blockId: block.id, jobId: update.jobId, jobRevision: ws.revision })
    await expect(platform.updateMapStitch(source.id, ws.id, next.revision, { action: 'bindJob', blockId: block.id, jobId: 'other-job', jobRevision: next.revision })).rejects.toMatchObject({ code: 'MAP_STITCH_JOB' })
    await expect(platform.updateMapStitch(source.id, ws.id, next.revision, { ...update, jobRevision: 9 })).rejects.toMatchObject({ code: 'MAP_STITCH_JOB' })
    await expect(platform.updateMapStitch(source.id, ws.id, next.revision, { ...update, imageDataURL: png(64, 64) })).rejects.toMatchObject({ code: 'MAP_STITCH_INVALID' })
    expect((await platform.getMapStitch(source.id))?.blocks[0]?.jobId).toBe(update.jobId)
    next = await platform.updateMapStitch(source.id, ws.id, next.revision, update)
    expect(next.blocks[0]).toMatchObject({ hasCandidate: true })
    expect(next.blocks[0]?.jobId).toBeUndefined()
    await expect(platform.updateMapStitch(source.id, ws.id, next.revision, update)).rejects.toMatchObject({ code: 'MAP_STITCH_JOB' })
  })

  it('serializes updates from the same revision and fails native adoption without changing the map', async () => {
    const { platform, source, ws } = await fixture()
    const updates = await Promise.allSettled([1, 2].map(() => platform.updateMapStitch(source.id, ws.id, ws.revision, {
      action: 'feather', blockId: ws.blocks[0]!.id, feather: { top: 0, right: 10, bottom: 20, left: 30 },
    })))
    expect(updates.filter((result) => result.status === 'fulfilled')).toHaveLength(1)
    const rejected = updates.find((result) => result.status === 'rejected') as PromiseRejectedResult
    expect(rejected.reason).toMatchObject({ code: 'MAP_STITCH_REVISION' })
    const next = (await platform.getMapStitch(source.id))!
    await expect(platform.applyMapStitch(source.id, ws.id, next.revision)).rejects.toMatchObject({ code: 'MAP_STITCH_MOCK_UNSUPPORTED' })
    expect(await platform.loadMap(source.id)).toEqual(source)
  })
})
