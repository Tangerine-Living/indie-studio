import { describe, expect, it } from 'vitest'
import { createMap, applyHeightDelta, tilesetFromAsset } from './model'
import { drawMap, isoCellAt, isoCellCenter, mapWorldRect } from './render'
import { mapSchema } from '../domain/schema'
import { renderMapPixels } from './outpaint'
import type { GameMap } from '../domain/types'

function isoMap(): GameMap {
  return createMap({
    name: '等距测试',
    width: 4,
    height: 4,
    tileSize: 32,
    tilesets: [],
    orientation: 'isometric',
  })
}

function fakeContext() {
  const calls: string[] = []
  const ctx = {
    canvas: { width: 400, height: 300 },
    globalAlpha: 1,
    globalCompositeOperation: 'source-over',
    imageSmoothingEnabled: false,
    fillStyle: '',
    strokeStyle: '',
    lineWidth: 1,
    font: '',
    textBaseline: 'alphabetic',
    clearRect: () => calls.push('clearRect'),
    fillRect: () => calls.push('fillRect'),
    strokeRect: () => calls.push('strokeRect'),
    beginPath: () => calls.push('beginPath'),
    moveTo: () => calls.push('moveTo'),
    lineTo: () => calls.push('lineTo'),
    closePath: () => calls.push('closePath'),
    clip: () => calls.push('clip'),
    fill: () => calls.push('fill'),
    stroke: () => calls.push('stroke'),
    save: () => calls.push('save'),
    restore: () => calls.push('restore'),
    translate: () => calls.push('translate'),
    rotate: () => calls.push('rotate'),
    scale: () => calls.push('scale'),
    transform: () => calls.push('transform'),
    arc: () => calls.push('arc'),
    setLineDash: () => calls.push('setLineDash'),
    fillText: () => calls.push('fillText'),
    drawImage: () => calls.push('drawImage'),
  }
  return { ctx: ctx as unknown as CanvasRenderingContext2D, calls }
}

describe('isometric geometry', () => {
  it('projects cell centers and maps them back to the same cell', () => {
    const map = isoMap()
    for (const cell of [{ x: 0, y: 0 }, { x: 3, y: 1 }, { x: 2, y: 3 }]) {
      const world = isoCellCenter(map, cell.x, cell.y)
      expect(isoCellAt(map, world.x, world.y)).toEqual(cell)
      // 记录高度后，抬高后的顶面中心仍应命中原格。
      const raisedMap = { ...map, heights: [{ ...cell, level: 2 }] }
      const raised = isoCellCenter(raisedMap, cell.x, cell.y, 2)
      expect(isoCellAt(raisedMap, raised.x, raised.y)).toEqual(cell)
    }
  })

  it('returns cells outside the map for far-away points', () => {
    const map = isoMap()
    const far = isoCellAt(map, 5000, 5000)
    expect(far.x).toBeGreaterThanOrEqual(map.width)
  })

  it('computes the diamond bounding box including height lift', () => {
    const map = isoMap()
    map.heights = [{ x: 1, y: 1, level: 2 }]
    const rect = mapWorldRect(map)
    // 8 格菱形：宽 (4+4)*64/2 = 256，高 (4+4)*32/2 = 128，再加 2 级抬升。
    expect(rect.width).toBe(256)
    expect(rect.height).toBe(128 + 2 * map.settings.heightStep)
    expect(rect.minX).toBe(-128)
  })
})

describe('per-cell height model', () => {
  it('raises, clamps and removes zero levels while keeping sort order', () => {
    const map = isoMap()
    let next = applyHeightDelta(map, [{ x: 2, y: 1 }, { x: 1, y: 1 }], 1)
    next = applyHeightDelta(next, [{ x: 1, y: 1 }], 1)
    expect(next.heights).toEqual([
      { x: 1, y: 1, level: 2 },
      { x: 2, y: 1, level: 1 },
    ])
    next = applyHeightDelta(next, [{ x: 1, y: 1 }, { x: 1, y: 1 }, { x: 1, y: 1 }], -1)
    expect(next.heights).toEqual([{ x: 2, y: 1, level: 1 }])
    for (let i = 0; i < 40; i += 1) next = applyHeightDelta(next, [{ x: 2, y: 1 }], 1)
    expect(next.heights?.[0]?.level).toBe(16)
  })
})

describe('isometric tilesets', () => {
  it('slices 2:1 cells and records their size', () => {
    const set = tilesetFromAsset(
      {
        id: 'asset-1',
        name: 'iso',
        type: 'tile',
        dimensions: { w: 256, h: 128 },
      } as never,
      32,
      'isometric',
    )
    expect(set).toMatchObject({ columns: 4, tileCount: 16, tileWidth: 64, tileHeight: 32 })
  })

  it('keeps square slicing for orthogonal maps', () => {
    const set = tilesetFromAsset(
      {
        id: 'asset-1',
        name: 'square',
        type: 'tile',
        dimensions: { w: 256, h: 128 },
      } as never,
      32,
      'orthogonal',
    )
    expect(set).toMatchObject({ columns: 8, tileCount: 32 })
    expect(set?.tileWidth).toBeUndefined()
  })
})

describe('isometric schema and rendering', () => {
  it('parses orientation, heights and side tiles', () => {
    const parsed = mapSchema.parse({
      id: 'm1',
      name: 'iso',
      tileSize: 32,
      width: 4,
      height: 4,
      orientation: 'isometric',
      heights: [{ x: 1, y: 1, level: 3 }],
      tilesets: [{ id: 's', assetId: 'a', tileSize: 32, columns: 4, tileCount: 16, sideTile: 2 }],
      layers: [],
      objects: [],
      settings: { heightStep: 16 },
    })
    expect(parsed.orientation).toBe('isometric')
    expect(parsed.heights).toEqual([{ x: 1, y: 1, level: 3 }])
    expect(parsed.tilesets[0]?.sideTile).toBe(2)
  })

  it('draws diamonds and side faces without touching the orthogonal path', () => {
    const map = isoMap()
    map.layers = [
      {
        id: 'ground', name: '地面', type: 'ground', elevation: 0, visible: true, opacity: 1,
        tiles: [{ x: 0, y: 0, set: 0, tile: 0 }, { x: 1, y: 0, set: 0, tile: 0 }],
      },
    ]
    map.tilesets = [{ id: 's', assetId: 'a', tileSize: 32, columns: 2, tileCount: 2 }]
    map.heights = [{ x: 1, y: 0, level: 2 }]
    const image = {} as CanvasImageSource
    const { ctx, calls } = fakeContext()
    expect(() => drawMap(ctx, {
      map,
      camera: { x: 0, y: 0, zoom: 1 },
      width: 400,
      height: 300,
      images: new Map([['a', image]]),
      grid: true,
      hover: { x: 1, y: 0 },
      rect: null,
      selectedObjectId: null,
      player: null,
      preview: false,
    })).not.toThrow()
    // 两个顶面 + 抬高格朝向观察者的两个侧壁。
    expect(calls.filter((call) => call === 'drawImage')).toHaveLength(4)
    expect(calls).toContain('clip')
    expect(calls).toContain('transform')
  })

  it('refuses pixel rendering used by AI expansion', () => {
    expect(renderMapPixels(isoMap(), new Map())).toBeNull()
  })
})
