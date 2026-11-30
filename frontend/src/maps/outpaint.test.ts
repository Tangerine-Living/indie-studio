import { afterEach, describe, expect, it, vi } from 'vitest'
import { createMap, createObject } from './model'
import { drawMap, type RenderState } from './render'
import { buildOutpaintFrames, mapRenderSizeProblem, readOutpaintPNG, renderMapPixels } from './outpaint'
import { mapSnapshotKey } from './sourceSnapshot'

const map = () => createMap({
  name: '像素图', width: 4, height: 4, tileSize: 16,
  tilesets: [{ id: 'set', assetId: 'atlas', tileSize: 16, columns: 1, tileCount: 1 }],
})

function context() {
  return {
    clearRect: vi.fn(), fillRect: vi.fn(), strokeRect: vi.fn(), fillText: vi.fn(),
    drawImage: vi.fn(), createPattern: vi.fn(), save: vi.fn(), restore: vi.fn(),
    beginPath: vi.fn(), moveTo: vi.fn(), lineTo: vi.fn(), stroke: vi.fn(),
    arc: vi.fn(), fill: vi.fn(), setLineDash: vi.fn(),
  }
}

afterEach(() => vi.restoreAllMocks())

describe('map render limits', () => {
  it('accepts maps that grew past the old 2048 cap but stay within the backend budget', () => {
    // 拼接一次后常见尺寸：80×35 格、32px 瓦片 = 2560×1120。
    expect(mapRenderSizeProblem(2560, 1120)).toBeNull()
    expect(mapRenderSizeProblem(4096, 3906)).toBeNull()
  })

  it('rejects only what the backend would also reject', () => {
    expect(mapRenderSizeProblem(8193, 100)).toContain('8192')
    expect(mapRenderSizeProblem(5000, 5000)).toContain('百万像素')
    expect(mapRenderSizeProblem(0, 100)).toBe('地图尺寸无效')
  })
})

describe('outpaint artwork input', () => {
  it('preserves generated PNG bytes without a canvas round-trip', async () => {
    // 后续字节故意包含任意值；这里只测试传输，不冒充 PNG 解码器。
    const bytes = Uint8Array.from([137, 80, 78, 71, 13, 10, 26, 10, 0, 31, 127, 128, 255])
    vi.spyOn(globalThis, 'fetch').mockResolvedValue({
      ok: true, arrayBuffer: async () => bytes.buffer,
    } as Response)
    const canvas = vi.spyOn(document, 'createElement')
    const result = await readOutpaintPNG('http://localhost/result.png')
    expect(result).toBe(`data:image/png;base64,${btoa(String.fromCharCode(...bytes))}`)
    expect(canvas).not.toHaveBeenCalled()
  })

  it('rejects failed downloads and non-PNG results', async () => {
    const fetcher = vi.spyOn(globalThis, 'fetch')
    fetcher.mockResolvedValueOnce({ ok: false } as Response)
    await expect(readOutpaintPNG('/missing.png')).rejects.toThrow('无法读取')
    fetcher.mockResolvedValueOnce({ ok: true, arrayBuffer: async () => new ArrayBuffer(8) } as Response)
    await expect(readOutpaintPNG('/invalid.png')).rejects.toThrow('PNG')
  })

  it('does not bake checkerboards, collision, placeholders, labels or editor overlays into artwork', () => {
    const source = map()
    source.layers.find((layer) => layer.type === 'ground')!.tiles = [{ x: 0, y: 0, set: 0, tile: 0 }]
    source.layers.push({ id: 'collision', name: '碰撞', type: 'collision', visible: true, opacity: 1, elevation: 0,
      tiles: [{ x: 1, y: 1, set: 0, tile: 0 }] })
    source.objects = [createObject('npc', 1, 1, 0), { ...createObject('prop', 2, 2, 1), assetId: 'art' }]
    const ctx = context()
    const state: RenderState = {
      map: source, camera: { x: 32, y: 32, zoom: 1 }, width: 64, height: 64,
      images: new Map([['atlas', {} as CanvasImageSource], ['art', {} as CanvasImageSource]]),
      artworkOnly: true, grid: true, hover: { x: 0, y: 0 }, rect: null,
      selectedObjectId: source.objects[1]!.id, player: { x: 8, y: 8 }, preview: false,
    }
    drawMap(ctx as unknown as CanvasRenderingContext2D, state)
    expect(ctx.clearRect).toHaveBeenCalledWith(0, 0, 64, 64)
    expect(ctx.drawImage).toHaveBeenCalledTimes(2)
    expect(ctx.fillRect).not.toHaveBeenCalled()
    expect(ctx.strokeRect).not.toHaveBeenCalled()
    expect(ctx.fillText).not.toHaveBeenCalled()
    expect(ctx.createPattern).not.toHaveBeenCalled()
    expect(ctx.arc).not.toHaveBeenCalled()
    expect(ctx.stroke).not.toHaveBeenCalled()
  })

  it('uses artwork-only rendering for native-pixel output', () => {
    const ctx = context()
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctx as unknown as CanvasRenderingContext2D)
    const source = map()
    const output = renderMapPixels(source, new Map())!
    expect([output.width, output.height]).toEqual([64, 64])
    expect(ctx.clearRect).toHaveBeenCalled()
    expect(ctx.fillRect).not.toHaveBeenCalled()
  })

  it('rejects oversized and invalid edge inputs before allocating a canvas', () => {
    const source = map()
    const create = vi.spyOn(document, 'createElement')
    expect(buildOutpaintFrames(source, new Map(), { top: 0, right: 256, bottom: 0, left: 0 })).toBeNull()
    expect(buildOutpaintFrames(source, new Map(), { top: 0, right: 0.5, bottom: 0, left: 0 })).toBeNull()
    expect(renderMapPixels({ ...source, width: 100000 }, new Map())).toBeNull()
    expect(create).not.toHaveBeenCalled()
  })

  it('ignores only save timestamps when comparing local snapshots', () => {
    const source = map()
    expect(mapSnapshotKey(source)).toBe(mapSnapshotKey({ ...source, updatedAt: 'later', createdAt: 'earlier' }))
    expect(mapSnapshotKey(source)).not.toBe(mapSnapshotKey({ ...source, width: source.width + 1 }))
    const changed = JSON.parse(JSON.stringify(source)) as typeof source
    changed.layers[0]!.visible = !changed.layers[0]!.visible
    expect(mapSnapshotKey(source)).not.toBe(mapSnapshotKey(changed))
  })
})
