import { describe, expect, it } from 'vitest'
import type { GameMap, MapLayer } from '../domain/types'
import {
  autotileCount,
  type Cell,
  autotileVariant,
  cardinalMask,
  clearTileCells,
  collisionAt,
  dropDanglingTiles,
  fillNewTerrain,
  floodCells,
  floodCollisionCells,
  mirrorCells,
  sameTileCells,
  createMap,
  createObject,
  objectAt,
  objectDepth,
  paintCells,
  paintStamp,
  removeTilesetFromMap,
  repaintAutotile,
  setCollision,
  solidAt,
  tileIndex,
} from './model'

function makeMap(width = 8, height = 8): GameMap {
  const map = createMap({
    name: '测试地图',
    width,
    height,
    tileSize: 32,
    tilesets: [{ id: 'ts', assetId: 'atlas', tileSize: 32, columns: 4, tileCount: 16 }],
  })
  return map
}

function ground(map: GameMap, autotile?: MapLayer['autotile']): MapLayer {
  const layer = map.layers.find((item) => item.type === 'ground')!
  return autotile ? { ...layer, autotile } : layer
}

function withAutotile(map: GameMap, autotile: MapLayer['autotile']): GameMap {
  return {
    ...map,
    layers: map.layers.map((layer) => (layer.type === 'ground' ? { ...layer, autotile } : layer)),
  }
}

describe('map autotiling', () => {
  it('maps the cardinal mask straight to a 16-tile variant', () => {
    expect(autotileCount('16')).toBe(16)
    for (let mask = 0; mask < 16; mask += 1) {
      expect(autotileVariant(mask, '16')).toBe(mask)
    }
  })

  it('lays out exactly 47 variants for the inner-corner mode', () => {
    expect(autotileCount('47')).toBe(47)
    const seen = new Set<number>()
    for (let mask = 0; mask < 16; mask += 1) {
      // 该遮罩允许的所有内角组合。
      const corners: number[] = []
      const pairs = [
        [1, 2, 1],
        [2, 4, 2],
        [4, 8, 4],
        [8, 1, 8],
      ] as const
      for (const [a, b, bit] of pairs) {
        if ((mask & a) !== 0 && (mask & b) !== 0) corners.push(bit)
      }
      for (let sub = 0; sub < 1 << corners.length; sub += 1) {
        let cornerMask = 0
        corners.forEach((bit, i) => {
          if ((sub & (1 << i)) !== 0) cornerMask |= bit
        })
        seen.add(autotileVariant(mask, '47', cornerMask))
      }
    }
    expect(seen.size).toBe(47)
    expect(Math.min(...seen)).toBe(0)
    expect(Math.max(...seen)).toBe(46)
  })

  it('computes cardinal masks from same-family neighbours only', () => {
    const map = makeMap(5, 5)
    const layer = ground(map, { set: 0, base: 0, mode: '16' })
    const index = tileIndex(layer)
    index.set('2,2', { x: 2, y: 2, set: 0, tile: 0 })
    index.set('3,2', { x: 3, y: 2, set: 0, tile: 5 })
    index.set('2,3', { x: 2, y: 3, set: 0, tile: 9 })
    expect(cardinalMask(map, layer, index, 2, 2)).toBe(2 | 4)
    expect(cardinalMask(map, layer, index, 3, 2)).toBe(8)
  })

  it('repaints borders after painting and keeps outside-the-map cells open', () => {
    const map = withAutotile(makeMap(5, 5), { set: 0, base: 0, mode: '16' })
    const layer = ground(map)
    const painted = paintCells(map, layer.id, [{ x: 1, y: 1 }, { x: 2, y: 1 }], 0, 0, true)
    const index = tileIndex(ground(painted))
    expect(index.get('1,1')?.tile).toBe(2)
    expect(index.get('2,1')?.tile).toBe(8)
    // 触碰地图边缘的补丁会把外部算作同一地形，
    // 因此边框会持续跟随绘制的形状。
    const edge = paintCells(map, layer.id, [{ x: 0, y: 0 }], 0, 0, true)
    const edgeTile = tileIndex(ground(edge)).get('0,0')
    expect(edgeTile?.tile).toBe(1 | 8)
  })

  it('leaves non-family tiles untouched when repainting', () => {
    const map = makeMap(4, 4)
    const layer = ground(map, { set: 0, base: 0, mode: '16' })
    const mixed: MapLayer = {
      ...layer,
      tiles: [
        { x: 0, y: 0, set: 0, tile: 0 },
        { x: 1, y: 1, set: 0, tile: 99 },
      ],
    }
    const repainted = repaintAutotile(mixed, map)
    expect(repainted.tiles.find((tile) => tile.x === 1 && tile.y === 1)?.tile).toBe(99)
  })
})

describe('map painting and collision', () => {
  it('overwrites a cell instead of duplicating it and sorts the result', () => {
    let map = makeMap(4, 4)
    const layerId = ground(map).id
    map = paintCells(map, layerId, [{ x: 2, y: 1 }, { x: 0, y: 3 }], 0, 1)
    map = paintCells(map, layerId, [{ x: 2, y: 1 }], 0, 7)
    const tiles = ground(map).tiles
    expect(tiles).toHaveLength(2)
    expect(tiles.find((tile) => tile.x === 2 && tile.y === 1)?.tile).toBe(7)
    expect(tiles[0]).toMatchObject({ x: 2, y: 1 })
    expect(tiles[1]).toMatchObject({ x: 0, y: 3 })
  })

  it('ignores cells outside the grid', () => {
    const map = makeMap(3, 3)
    const next = paintCells(map, ground(map).id, [{ x: -1, y: 0 }, { x: 3, y: 3 }], 0, 1)
    expect(ground(next).tiles).toHaveLength(0)
  })

  it('paints a multi-tile stamp with each cell carrying its own tile', () => {
    const map = makeMap(4, 4)
    const cells: Cell[] = [
      { x: 1, y: 1, tile: 0 },
      { x: 2, y: 1, tile: 1 },
      { x: 1, y: 2, tile: 4 },
      { x: 2, y: 2, tile: 5 },
    ]
    const painted = paintStamp(map, ground(map).id, cells, 0, (cell) => cell.tile ?? 0)
    const tile = (x: number, y: number) =>
      ground(painted).tiles.find((item) => item.x === x && item.y === y)
    expect(tile(1, 1)).toEqual({ x: 1, y: 1, set: 0, tile: 0 })
    expect(tile(2, 1)).toEqual({ x: 2, y: 1, set: 0, tile: 1 })
    expect(tile(1, 2)).toEqual({ x: 1, y: 2, set: 0, tile: 4 })
    expect(tile(2, 2)).toEqual({ x: 2, y: 2, set: 0, tile: 5 })
  })

  it('uses the shared tile for cells without their own in a stamp', () => {
    const map = makeMap(4, 4)
    const painted = paintStamp(
      map,
      ground(map).id,
      [{ x: 1, y: 1 }, { x: 2, y: 2, tile: 7 }],
      0,
      (cell) => cell.tile ?? 3,
    )
    const tile = (x: number, y: number) =>
      ground(painted).tiles.find((item) => item.x === x && item.y === y)
    expect(tile(1, 1)).toEqual({ x: 1, y: 1, set: 0, tile: 3 })
    expect(tile(2, 2)).toEqual({ x: 2, y: 2, set: 0, tile: 7 })
  })

  it('adds and removes collision cells, and blocks solid objects', () => {
    let map = makeMap(4, 4)
    map = setCollision(map, [{ x: 1, y: 1 }], true)
    expect(collisionAt(map, 1, 1)).toBe(true)
    expect(solidAt(map, 1.5 * 32, 1.5 * 32)).toBe(true)
    expect(solidAt(map, -1, 0)).toBe(true)

    map = setCollision(map, [{ x: 1, y: 1 }], false)
    expect(collisionAt(map, 1, 1)).toBe(false)
    expect(solidAt(map, 1.5 * 32, 1.5 * 32)).toBe(false)

    const chest = { ...createObject('chest', 2, 2), solid: true }
    map = { ...map, objects: [chest] }
    expect(solidAt(map, 2.5 * 32, 2.5 * 32)).toBe(true)
    expect(objectAt(map, 2.5 * 32, 2.5 * 32)?.id).toBe(chest.id)
    expect(objectAt(map, 0.5 * 32, 0.5 * 32)).toBeNull()
  })
})

describe('map objects', () => {
  it('sorts depth by the bottom edge plus elevation', () => {
    const map = makeMap()
    const object = { ...createObject('npc', 2, 3), w: 1, h: 2, elevation: 2 }
    expect(objectDepth(object, map)).toBe((3 + 2) * 32 + 2 * map.settings.heightStep)
  })

  it('creates kind-specific defaults', () => {
    expect(createObject('spawn', 1, 1)).toMatchObject({ ySort: true, solid: false })
    expect(createObject('npc', 1, 1)).toMatchObject({ solid: true })
    expect(createObject('trigger', 1, 1)).toMatchObject({ ySort: false, solid: false })
  })
})
describe('removing a tileset', () => {
  it('drops its tiles and shifts the later sets down', () => {
    const map = createMap({
      name: '三套图集',
      width: 4,
      height: 4,
      tileSize: 32,
      tilesets: [
        { id: 'a', assetId: 'atlas-a', tileSize: 32, columns: 4, tileCount: 16 },
        { id: 'b', assetId: 'atlas-b', tileSize: 32, columns: 4, tileCount: 16 },
        { id: 'c', assetId: 'atlas-c', tileSize: 32, columns: 4, tileCount: 16 },
      ],
    })
    const ground = map.layers.find((layer) => layer.type === 'ground')!
    ground.tiles = [
      { x: 0, y: 0, set: 0, tile: 1 },
      { x: 1, y: 0, set: 1, tile: 2 },
      { x: 2, y: 0, set: 2, tile: 3 },
    ]
    ground.autotile = { set: 2, base: 0, mode: '47' }

    const next = removeTilesetFromMap(map, 1)
    expect(next.tilesets.map((set) => set.id)).toEqual(['a', 'c'])
    const layer = next.layers.find((item) => item.type === 'ground')!
    // 被删除图集的图块已消失；第三个图集现在是索引 1。
    expect(layer.tiles).toEqual([
      { x: 0, y: 0, set: 0, tile: 1 },
      { x: 2, y: 0, set: 1, tile: 3 },
    ])
    expect(layer.autotile?.set).toBe(1)
  })

  it('clears autotile families that pointed at the removed set', () => {
    const map = makeMap()
    const layer = map.layers.find((item) => item.type === 'ground')!
    layer.autotile = { set: 0, base: 0, mode: '47' }
    const next = removeTilesetFromMap(map, 0)
    expect(next.layers.find((item) => item.type === 'ground')!.autotile).toBeUndefined()
  })
})

describe('map fill and symmetry', () => {
  it('floods only the connected run of the same tile', () => {
    const map = makeMap(6, 6)
    const layer = ground(map)
    const painted = paintCells(map, layer.id, [
      { x: 0, y: 0 },
      { x: 1, y: 0 },
      { x: 4, y: 4 },
    ], 0, 3)
    const cells = floodCells(painted, layer.id, { x: 0, y: 0 })
    expect(cells.map((cell) => `${cell.x},${cell.y}`).sort()).toEqual(['0,0', '1,0'])
  })

  it('fills an empty region when the bucket starts on a blank cell', () => {
    const map = makeMap(4, 4)
    const layer = ground(map)
    const blocked = paintCells(map, layer.id, [{ x: 2, y: 0 }], 0, 1)
    const cells = floodCells(blocked, layer.id, { x: 0, y: 0 })
    expect(cells).toHaveLength(15)
  })

  it('replaces every cell carrying the clicked tile', () => {
    const map = makeMap(5, 5)
    const layer = ground(map)
    const painted = paintCells(map, layer.id, [
      { x: 0, y: 0 },
      { x: 3, y: 2 },
      { x: 1, y: 1 },
    ], 0, 7)
    const cells = sameTileCells(painted, layer.id, { x: 1, y: 1 })
    expect(cells.map((cell) => `${cell.x},${cell.y}`).sort()).toEqual(['0,0', '1,1', '3,2'])
  })

  it('mirrors cells across the map centre', () => {
    const map = makeMap(6, 4)
    const cells = mirrorCells(map, [{ x: 1, y: 1 }], 'h')
    expect(cells.map((cell) => `${cell.x},${cell.y}`).sort()).toEqual(['1,1', '4,1'])
    const both = mirrorCells(map, [{ x: 1, y: 1 }], 'both')
    expect(both.map((cell) => `${cell.x},${cell.y}`).sort()).toEqual(['1,1', '1,2', '4,1', '4,2'])
  })

  it('floods the collision layer by solidity', () => {
    const map = makeMap(5, 5)
    const solidCells = [{ x: 0, y: 0 }, { x: 1, y: 0 }, { x: 3, y: 3 }]
    const marked = setCollision(map, solidCells, true)
    const filled = floodCollisionCells(marked, { x: 0, y: 0 })
    expect(filled.map((cell) => `${cell.x},${cell.y}`).sort()).toEqual(['0,0', '1,0'])
  })
})

describe('dangling tiles before the first tileset', () => {
  it('drops cells that point at a missing set', () => {
    const map = makeMap(4, 4)
    const layer = ground(map)
    const painted = paintCells(map, layer.id, [{ x: 1, y: 1 }], 0, 3)
    const withoutSets = { ...painted, tilesets: [] }
    const repaired = dropDanglingTiles(withoutSets)
    expect(repaired.layers.find((item) => item.id === layer.id)!.tiles).toEqual([])
  })

  it('keeps valid cells and collision marks', () => {
    const map = makeMap(4, 4)
    const layer = ground(map)
    const painted = paintCells(map, layer.id, [{ x: 1, y: 1 }], 0, 3)
    const marked = setCollision(painted, [{ x: 2, y: 2 }], true)
    const repaired = dropDanglingTiles(marked)
    expect(repaired.layers.find((item) => item.id === layer.id)!.tiles).toHaveLength(1)
    expect(
      repaired.layers.find((item) => item.type === 'collision')!.tiles,
    ).toHaveLength(1)
  })

  it('clears tile layers when a map gets its first tileset', () => {
    const map = makeMap(4, 4)
    const layer = ground(map)
    const painted = paintCells(map, layer.id, [{ x: 0, y: 0 }, { x: 1, y: 0 }], 0, 0)
    const marked = setCollision(painted, [{ x: 3, y: 3 }], true)
    const cleared = clearTileCells(marked)
    expect(cleared.layers.find((item) => item.id === layer.id)!.tiles).toEqual([])
    expect(cleared.layers.find((item) => item.type === 'collision')!.tiles).toHaveLength(1)
  })
})

describe('canvas growth', () => {
  it('extends autotile layers into the new border', () => {
    const map = makeMap(4, 4)
    const auto = withAutotile(map, { set: 0, base: 0, mode: '16' })
    const grown = { ...auto, width: 5, height: 5 }
    const filled = fillNewTerrain(grown, { top: 1, right: 1, bottom: 0, left: 0 })
    const layer = filled.layers.find((item) => item.type === 'ground')!
    // 新的顶行与右列已绘制；旧的 4×4 未受影响。
    expect(layer.tiles.some((tile) => tile.y === 0)).toBe(true)
    expect(layer.tiles.some((tile) => tile.x === 4)).toBe(true)
    expect(layer.tiles.every((tile) => tile.y === 0 || tile.x === 4)).toBe(true)
  })

  it('leaves the map alone when nothing grew', () => {
    const map = makeMap(4, 4)
    const auto = withAutotile(map, { set: 0, base: 0, mode: '16' })
    expect(fillNewTerrain(auto, { top: 0, right: 0, bottom: 0, left: 0 })).toBe(auto)
  })
})

describe('sparse paint updates', () => {
  it('inserts stroke cells in order instead of re-sorting the layer', () => {
    const map = makeMap(6, 6)
    const layer = ground(map)
    // 先预填一块 4x4 的地图，再绘制一个存在的单元格和一个
    // 不存在的单元格，顺序打乱。
    const cells: Cell[] = []
    for (let y = 0; y < 4; y += 1) {
      for (let x = 0; x < 4; x += 1) cells.push({ x, y })
    }
    const filled = paintCells(map, layer.id, cells, 0, 0)
    const next = paintCells(filled, layer.id, [{ x: 5, y: 5 }, { x: 0, y: 0 }], 0, 2)
    const tiles = next.layers.find((item) => item.id === layer.id)!.tiles
    expect(tiles).toHaveLength(17)
    expect(tiles[0]).toEqual({ x: 0, y: 0, set: 0, tile: 2 })
    expect(tiles.at(-1)).toEqual({ x: 5, y: 5, set: 0, tile: 2 })
    // 仍然严格有序。
    for (let index = 1; index < tiles.length; index += 1) {
      expect(tiles[index].y > tiles[index - 1].y || (tiles[index].y === tiles[index - 1].y && tiles[index].x > tiles[index - 1].x)).toBe(true)
    }
  })

  it('overwrites existing cells in place', () => {
    const map = makeMap(4, 4)
    const layer = ground(map)
    const base = paintCells(map, layer.id, [{ x: 1, y: 1 }], 0, 0)
    const next = paintCells(base, layer.id, [{ x: 1, y: 1 }], 0, 3)
    const tiles = next.layers.find((item) => item.id === layer.id)!.tiles
    expect(tiles).toHaveLength(1)
    expect(tiles[0].tile).toBe(3)
  })
})
