import type {
  Asset,
  AutotileMode,
  GameMap,
  MapLayer,
  MapLayerType,
  MapObject,
  MapObjectKind,
  MapTile,
  MapTileset,
  MapOrientation,
} from '../domain/types'
import { newID, nowISO } from '../lib/utils'

/** 地图画布提供的工具；与图层类型分开定义。 */
export type MapTool =
  | 'brush'
  | 'eraser'
  | 'bucket'
  | 'rect'
  | 'eyedropper'
  | 'collision'
  | 'object'
  | 'height'

export interface Cell {
  x: number
  y: number
  /** 多瓦片选区落笔时该格使用的瓦片序号；普通笔触不填，沿用当前选中的瓦片。 */
  tile?: number
}

/** 从图集框选的一块矩形瓦片区，按行优先展开成落笔图块。 */
export interface TileStamp {
  /** 选区所在的图集。 */
  set: number
  /** 选区左上角的瓦片序号。 */
  tile: number
  width: number
  height: number
  /** 行优先的瓦片序号，长度恒为 width × height。 */
  tiles: number[]
}

export const TILE_SIZE_OPTIONS = [16, 24, 32, 48] as const

export const LAYER_PRESETS: ReadonlyArray<{ type: MapLayerType; name: string }> = [
  { type: 'ground', name: '地面' },
  { type: 'decoration', name: '装饰' },
  { type: 'building', name: '建筑' },
  { type: 'roof', name: '屋顶' },
  { type: 'object', name: '对象' },
  { type: 'collision', name: '碰撞' },
  { type: 'light', name: '光照' },
]

export const OBJECT_KIND_LABELS: Record<MapObjectKind, string> = {
  spawn: '出生点',
  npc: 'NPC',
  chest: '宝箱',
  trigger: '触发器',
  building: '建筑',
  prop: '道具',
}

export const OBJECT_KIND_COLORS: Record<MapObjectKind, string> = {
  spawn: '#6ec6e8',
  npc: '#f2b84b',
  chest: '#d98f4a',
  trigger: '#8ccf6f',
  building: '#b85c38',
  prop: '#c94f4f',
}

export function tileIndex(layer: MapLayer): Map<string, MapTile> {
  const index = new Map<string, MapTile>()
  for (const tile of layer.tiles) index.set(`${tile.x},${tile.y}`, tile)
  return index
}

export function findLayer(map: GameMap, id: string): MapLayer | undefined {
  return map.layers.find((layer) => layer.id === id)
}

/* ------------------------------------------------------------- 自动拼贴 */

const CORNERS = [
  { bit: 1, a: 1, b: 2 }, // 东北：N + E
  { bit: 2, a: 2, b: 4 }, // 东南：E + S
  { bit: 4, a: 4, b: 8 }, // 西南：S + W
  { bit: 8, a: 8, b: 1 }, // 西北：W + N
]

/** 一个基本方向遮罩的已填内角数量（N=1、E=2、S=4、W=8）。 */
export function cornerCount(mask: number): number {
  return CORNERS.reduce((count, corner) => {
    return count + ((mask & corner.a) !== 0 && (mask & corner.b) !== 0 ? 1 : 0)
  }, 0)
}

export function autotileCount(mode: AutotileMode): number {
  return mode === '16' ? 16 : 47
}

/**
 * 基本方向遮罩的变体索引。16 模式把遮罩直接映射为
 * 一个变体。47 模式加上内角组合，按遮罩逐个排列
 * （遮罩顺序 0..15，内角依次为 NE、SE、SW、NW）；`corners` 标记哪些对角
 * 邻格属于同一地形。47 格图集必须遵循该
 * 顺序；布局任意的图集应使用 16 模式。
 */
export function autotileVariant(mask: number, mode: AutotileMode, corners = 0): number {
  if (mode === '16') return mask
  let offset = 0
  for (let m = 0; m < mask; m += 1) offset += 1 << cornerCount(m)
  const enabled = CORNERS.filter(
    (corner) => (mask & corner.a) !== 0 && (mask & corner.b) !== 0,
  )
  let sub = 0
  enabled.forEach((corner, i) => {
    if ((corners & corner.bit) !== 0) sub |= 1 << i
  })
  return offset + sub
}

export function autotileFamily(layer: MapLayer): { set: number; base: number; count: number } | null {
  const cfg = layer.autotile
  if (!cfg) return null
  return { set: cfg.set, base: cfg.base, count: autotileCount(cfg.mode) }
}

export function isFamilyTile(
  tile: MapTile | undefined,
  family: { set: number; base: number; count: number } | null,
): boolean {
  if (!tile || !family) return false
  return (
    tile.set === family.set && tile.tile >= family.base && tile.tile < family.base + family.count
  )
}

/** 单个单元格的基本方向遮罩，把地图外部的邻格视为同一地形。 */
export function cardinalMask(
  map: Pick<GameMap, 'width' | 'height'>,
  layer: MapLayer,
  index: Map<string, MapTile>,
  x: number,
  y: number,
): number {
  const family = autotileFamily(layer)
  const same = (nx: number, ny: number): boolean => {
    if (nx < 0 || ny < 0 || nx >= map.width || ny >= map.height) return true
    return isFamilyTile(index.get(`${nx},${ny}`), family)
  }
  let mask = 0
  if (same(x, y - 1)) mask |= 1
  if (same(x + 1, y)) mask |= 2
  if (same(x, y + 1)) mask |= 4
  if (same(x - 1, y)) mask |= 8
  return mask
}

/** 47 格变体的对角占用位（NE=1、SE=2、SW=4、NW=8）。 */
export function diagonalMask(
  map: Pick<GameMap, 'width' | 'height'>,
  layer: MapLayer,
  index: Map<string, MapTile>,
  x: number,
  y: number,
): number {
  const family = autotileFamily(layer)
  const same = (nx: number, ny: number): boolean => {
    if (nx < 0 || ny < 0 || nx >= map.width || ny >= map.height) return true
    return isFamilyTile(index.get(`${nx},${ny}`), family)
  }
  let mask = 0
  if (same(x + 1, y - 1)) mask |= 1
  if (same(x + 1, y + 1)) mask |= 2
  if (same(x - 1, y + 1)) mask |= 4
  if (same(x - 1, y - 1)) mask |= 8
  return mask
}

/**
 * 依据邻格重绘该图层自动拼贴族中的每个图块。
 * 在每次绘制后调用，使边框跟随正在绘制的形状。
 */
export function repaintAutotile(layer: MapLayer, map: Pick<GameMap, 'width' | 'height'>): MapLayer {
  const cfg = layer.autotile
  if (!cfg) return layer
  const index = tileIndex(layer)
  const family = autotileFamily(layer)
  const tiles = layer.tiles.map((tile) => {
    if (!isFamilyTile(tile, family)) return tile
    const mask = cardinalMask(map, layer, index, tile.x, tile.y)
    const corners = cfg.mode === '47' ? diagonalMask(map, layer, index, tile.x, tile.y) : 0
    return { ...tile, set: cfg.set, tile: cfg.base + autotileVariant(mask, cfg.mode, corners) }
  })
  return { ...layer, tiles }
}

/* -------------------------------------------------------------- 绘制 */

function replaceLayer(map: GameMap, layerId: string, next: MapLayer): GameMap {
  return { ...map, layers: map.layers.map((layer) => (layer.id === layerId ? next : layer)) }
}

/** 在某一图层上绘制（或覆盖）单元格，然后刷新自动拼贴边框。 */
export function paintCells(
  map: GameMap,
  layerId: string,
  cells: Cell[],
  set: number,
  tile: number,
  autotile = true,
): GameMap {
  return paintStamp(map, layerId, cells, set, () => tile, autotile)
}

/**
 * 与 paintCells 相同，但每格可以取自己的瓦片序号，
 * 供图集里框选的多瓦片 Stamp 使用。
 */
export function paintStamp(
  map: GameMap,
  layerId: string,
  cells: Cell[],
  set: number,
  tileAt: (cell: Cell) => number,
  autotile = true,
): GameMap {
  const layer = findLayer(map, layerId)
  if (!layer) return map
  let next: MapLayer
  if (cells.length * 16 < layer.tiles.length && tilesAreSorted(layer.tiles)) {
    const tiles = layer.tiles.slice()
    for (const cell of cells) {
      if (cell.x < 0 || cell.y < 0 || cell.x >= map.width || cell.y >= map.height) continue
      const at = lowerBoundTiles(tiles, cell.y, cell.x)
      if (tiles[at]?.x === cell.x && tiles[at]?.y === cell.y) {
        tiles[at] = { x: cell.x, y: cell.y, set, tile: tileAt(cell) }
      } else {
        tiles.splice(at, 0, { x: cell.x, y: cell.y, set, tile: tileAt(cell) })
      }
    }
    next = { ...layer, tiles }
  } else {
    const index = tileIndex(layer)
    for (const cell of cells) {
      if (cell.x < 0 || cell.y < 0 || cell.x >= map.width || cell.y >= map.height) continue
      index.set(`${cell.x},${cell.y}`, { x: cell.x, y: cell.y, set, tile: tileAt(cell) })
    }
    next = {
      ...layer,
      tiles: [...index.values()].sort((a, b) => a.y - b.y || a.x - b.x),
    }
  }
  if (autotile && layer.autotile) next = repaintAutotile(next, map)
  return replaceLayer(map, layerId, next)
}

export function eraseCells(map: GameMap, layerId: string, cells: Cell[]): GameMap {
  const layer = findLayer(map, layerId)
  if (!layer) return map
  const doomed = new Set(cells.map((cell) => cell.y * map.width + cell.x))
  let next: MapLayer = {
    ...layer,
    tiles: layer.tiles.filter((tile) => !doomed.has(tile.y * map.width + tile.x)),
  }
  if (layer.autotile) next = repaintAutotile(next, map)
  return replaceLayer(map, layerId, next)
}

/** 添加或移除碰撞单元格；碰撞图层不存储图块。 */
export function setCollision(map: GameMap, cells: Cell[], solid: boolean): GameMap {
  const layer = findLayer(map, 'collision') ?? map.layers.find((item) => item.type === 'collision')
  if (!layer) return map
  const index = tileIndex(layer)
  for (const cell of cells) {
    if (cell.x < 0 || cell.y < 0 || cell.x >= map.width || cell.y >= map.height) continue
    if (solid) index.set(`${cell.x},${cell.y}`, { x: cell.x, y: cell.y, set: 0, tile: 0 })
    else index.delete(`${cell.x},${cell.y}`)
  }
  const next: MapLayer = {
    ...layer,
    tiles: [...index.values()].sort((a, b) => a.y - b.y || a.x - b.x),
  }
  return replaceLayer(map, layer.id, next)
}

export function collisionAt(map: GameMap, x: number, y: number): boolean {
  const layer = map.layers.find((item) => item.type === 'collision')
  if (!layer) return false
  return layer.tiles.some((tile) => tile.x === x && tile.y === y)
}

/** 某图层上光标下的图块，供吸管使用。 */
export function tileAt(layer: MapLayer, x: number, y: number): MapTile | null {
  return layer.tiles.find((tile) => tile.x === x && tile.y === y) ?? null
}

/* --------------------------------------------------------------- 物件 */

export function objectDepth(object: MapObject, map: GameMap): number {
  return (object.y + object.h) * map.tileSize + object.elevation * map.settings.heightStep
}

export function createObject(
  kind: MapObjectKind,
  cellX: number,
  cellY: number,
  index = 0,
): MapObject {
  const color = OBJECT_KIND_COLORS[kind]
  return {
    id: newID(),
    name: `${OBJECT_KIND_LABELS[kind]}${index > 0 ? ` ${index + 1}` : ''}`,
    kind,
    x: cellX,
    y: cellY,
    w: 1,
    h: 1,
    elevation: 0,
    ySort: kind !== 'trigger',
    roofFade: false,
    solid: kind === 'npc' || kind === 'chest' || kind === 'building',
    color,
    properties: {},
  }
}

export function addObject(map: GameMap, object: MapObject): GameMap {
  return { ...map, objects: [...map.objects, object] }
}

export function updateObject(map: GameMap, object: MapObject): GameMap {
  return {
    ...map,
    objects: map.objects.map((item) => (item.id === object.id ? object : item)),
  }
}

export function removeObject(map: GameMap, id: string): GameMap {
  return { ...map, objects: map.objects.filter((item) => item.id !== id) }
}

/** 包含某个世界像素点的最上层物件。 */
export function objectAt(map: GameMap, px: number, py: number): MapObject | null {
  for (let i = map.objects.length - 1; i >= 0; i -= 1) {
    const object = map.objects[i]
    const left = object.x * map.tileSize
    const top = object.y * map.tileSize
    if (px >= left && py >= top && px <= left + object.w * map.tileSize && py <= top + object.h * map.tileSize) {
      return object
    }
  }
  return null
}

/** 当碰撞单元格或实体物件覆盖某世界点时阻止移动。 */
export function solidAt(map: GameMap, px: number, py: number): boolean {
  if (px < 0 || py < 0 || px >= map.width * map.tileSize || py >= map.height * map.tileSize) {
    return true
  }
  const cx = Math.floor(px / map.tileSize)
  const cy = Math.floor(py / map.tileSize)
  if (collisionAt(map, cx, cy)) return true
  return map.objects.some((object) => {
    if (!object.solid) return false
    const left = object.x * map.tileSize
    const top = object.y * map.tileSize
    return px >= left && py >= top && px <= left + object.w * map.tileSize && py <= top + object.h * map.tileSize
  })
}

/* ------------------------------------------------------------ 创建地图 */

function makeLayer(type: MapLayerType, name: string): MapLayer {
  return {
    id: type === 'object' ? 'objects' : type,
    name,
    type,
    elevation: 0,
    visible: true,
    opacity: type === 'collision' ? 0.5 : 1,
    tiles: [],
  }
}

export function defaultLayers(): MapLayer[] {
  return (['ground', 'decoration', 'building', 'roof', 'object', 'collision'] as MapLayerType[]).map(
    (type) => makeLayer(type, LAYER_PRESETS.find((preset) => preset.type === type)?.name ?? type),
  )
}

export function tilesetFromAsset(
  asset: Asset,
  mapTileSize = 32,
  orientation: MapOrientation = 'orthogonal',
): MapTileset | null {
  const cellW = orientation === 'isometric' ? mapTileSize * 2 : mapTileSize
  const cellH = mapTileSize
  if (asset.type !== 'tile' || asset.dimensions.w < cellW || asset.dimensions.h < cellH) {
    return null
  }
  const columns = Math.floor(asset.dimensions.w / cellW)
  const rows = Math.floor(asset.dimensions.h / cellH)
  if (columns < 1 || rows < 1) return null
  return {
    id: `ts-${asset.id.replace(/[^A-Za-z0-9]/g, '').slice(0, 10) || 'atlas'}`,
    assetId: asset.id,
    tileSize: mapTileSize,
    columns,
    tileCount: columns * rows,
    ...(orientation === 'isometric' ? { tileWidth: cellW, tileHeight: cellH } : {}),
  }
}

export interface NewMapOptions {
  name: string
  width: number
  height: number
  tileSize: number
  tilesets: MapTileset[]
  orientation?: MapOrientation
}

/** 空值/旧地图都按正交处理。 */
export function effectiveOrientation(map: GameMap): MapOrientation {
  return map.orientation === 'isometric' ? 'isometric' : 'orthogonal'
}

/**
 * 图集的源切片尺寸（不是画布上的显示尺寸）。等距原生图集为 2:1；
 * 方形图集保持 tileSize 切片，渲染时再拉伸到菱形。
 */
export function tilesetCellSize(
  map: GameMap,
  set: MapTileset | undefined,
): { width: number; height: number } {
  const fallback = set?.tileSize || map.tileSize
  return {
    width: set?.tileWidth || fallback,
    height: set?.tileHeight || fallback,
  }
}

/** 把稀疏高度列表转成按 `x,y` 查询的索引，渲染与拾取共用。 */
export function heightIndex(map: GameMap): Map<string, number> {
  const index = new Map<string, number>()
  for (const item of map.heights ?? []) {
    if (item.level > 0) index.set(`${item.x},${item.y}`, item.level)
  }
  return index
}

/** 读取某格高度；0 表示平地。 */
export function heightAt(map: GameMap, x: number, y: number): number {
  return heightIndex(map).get(`${x},${y}`) ?? 0
}

/** 按笔触增减高度（-1 降低、+1 抬高），返回新的稀疏高度列表。 */
export function applyHeightDelta(
  map: GameMap,
  cells: Array<{ x: number; y: number }>,
  delta: number,
): GameMap {
  const index = heightIndex(map)
  for (const cell of cells) {
    if (cell.x < 0 || cell.y < 0 || cell.x >= map.width || cell.y >= map.height) continue
    const key = `${cell.x},${cell.y}`
    const next = Math.max(0, Math.min(16, (index.get(key) ?? 0) + delta))
    if (next <= 0) index.delete(key)
    else index.set(key, next)
  }
  const heights = [...index.entries()]
    .map(([key, level]) => {
      const [x, y] = key.split(',').map(Number)
      return { x, y, level }
    })
    .sort((a, b) => a.y - b.y || a.x - b.x)
  return { ...map, heights }
}

export function createMap(options: NewMapOptions): GameMap {
  const now = nowISO()
  return {
    schemaVersion: 1,
    id: newID(),
    name: options.name.trim() || '未命名地图',
    tileSize: options.tileSize,
    width: Math.max(1, Math.min(1024, Math.round(options.width))),
    height: Math.max(1, Math.min(1024, Math.round(options.height))),
    tilesets: options.tilesets,
    layers: defaultLayers(),
    objects: [],
    orientation: options.orientation ?? 'orthogonal',
    heights: [],
    settings: {
      ySort: true,
      roofFade: true,
      heightStep: Math.round(options.tileSize / 2) || 16,
      ambient: '#8090a0',
    },
    createdAt: now,
    updatedAt: now,
  }
}

/**
 * 从地图中移除一个图集并修复所有指向它的引用：用该图集绘制的
 * 图块被丢弃，其后的图集下移，使其
 * 索引仍指向同一图块。被删图集上的自动拼贴族
 * 会被清空。缺少这一步，删除图集会悄然重绘地图，
 * 换成别人的图块。
 */
export function removeTilesetFromMap(map: GameMap, index: number): GameMap {
  if (index < 0 || index >= map.tilesets.length) return map
  const tilesets = map.tilesets.filter((_, i) => i !== index)
  const layers = map.layers.map((layer) => {
    const tiles = layer.tiles
      .filter((tile) => tile.set !== index)
      .map((tile) => (tile.set > index ? { ...tile, set: tile.set - 1 } : tile))
    const autotile = layer.autotile
      ? layer.autotile.set === index
        ? undefined
        : layer.autotile.set > index
          ? { ...layer.autotile, set: layer.autotile.set - 1 }
          : layer.autotile
      : undefined
    return { ...layer, tiles, autotile }
  })
  return { ...map, tilesets, layers }
}

/* ---------------------------------------------------- 画布扩展 */

/** 以单元格为单位的画布扩展量，每侧一个值。 */
export interface MapEdges {
  top: number
  right: number
  bottom: number
  left: number
}

/**
 * 用每个自动拼贴图层的基础图块把图层扩展到新的边框单元格，
 * 然后重绘边框，使旧边缘与扩展后的画布融为一体。
 */
export function fillNewTerrain(map: GameMap, edges: MapEdges): GameMap {
  const oldWidth = map.width - edges.left - edges.right
  const oldHeight = map.height - edges.top - edges.bottom
  const cells: Cell[] = []
  for (let y = 0; y < map.height; y += 1) {
    for (let x = 0; x < map.width; x += 1) {
      const insideOld =
        x >= edges.left && x < edges.left + oldWidth && y >= edges.top && y < edges.top + oldHeight
      if (!insideOld) cells.push({ x, y })
    }
  }
  if (cells.length === 0) return map
  let next = map
  for (const layer of map.layers) {
    if (!layer.autotile || layer.type === 'collision' || layer.type === 'object') continue
    next = paintCells(next, layer.id, cells, layer.autotile.set, layer.autotile.base, true)
  }
  return next
}

/* ------------------------------------------------------ 填充与对称 */

export type SymmetryAxis = 'none' | 'h' | 'v' | 'both'

/**
 * 以地图中心为轴镜像已绘制的单元格，使一笔同时落在两侧，
 * `h` 左右翻转，`v` 上下翻转。
 */
export function mirrorCells(
  map: Pick<GameMap, 'width' | 'height'>,
  cells: Cell[],
  symmetry: SymmetryAxis,
): Cell[] {
  if (symmetry === 'none') return cells
  const mirrorX = symmetry === 'h' || symmetry === 'both'
  const mirrorY = symmetry === 'v' || symmetry === 'both'
  const out: Cell[] = []
  // 扁平索引去重比字符串键更快，且同样精确。
  const seen = new Set<number>()
  const width = map.width
  const push = (x: number, y: number) => {
    if (x < 0 || y < 0 || x >= width || y >= map.height) return
    const key = y * width + x
    if (seen.has(key)) return
    seen.add(key)
    out.push({ x, y })
  }
  for (const cell of cells) {
    push(cell.x, cell.y)
    if (mirrorX) push(map.width - 1 - cell.x, cell.y)
    if (mirrorY) push(cell.x, map.height - 1 - cell.y)
    if (mirrorX && mirrorY) push(map.width - 1 - cell.x, map.height - 1 - cell.y)
  }
  return out
}

/**
 * 稀疏更新路径：一次笔触只会触及某图层上的少数单元格，
 * 而该图层可能已容纳数百个图块，因此在有序数组内直接替换
 * 胜过每次指针移动都重建索引并重新排序整个图层。
 */
function tileOrder(a: MapTile, b: MapTile): number {
  return a.y - b.y || a.x - b.x
}

/** 有序数组中第一个不小于 (y, x) 的图块的索引。 */
function lowerBoundTiles(tiles: MapTile[], y: number, x: number): number {
  let lo = 0
  let hi = tiles.length
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    const tile = tiles[mid]
    if (tile.y < y || (tile.y === y && tile.x < x)) lo = mid + 1
    else hi = mid
  }
  return lo
}

/** 数组已按渲染顺序（先 y 后 x）排列时为 true。 */
function tilesAreSorted(tiles: MapTile[]): boolean {
  for (let index = 1; index < tiles.length; index += 1) {
    if (tileOrder(tiles[index - 1], tiles[index]) > 0) return false
  }
  return true
}

/** 图块 ID 打包为一个整数：| 图集（<=32） | 图块（<=4096） |。 */
const TILE_STRIDE = 4096

/** 扁平索引 → 单元格，泛洪辅助函数共用。 */
function floodRun(map: GameMap, start: Cell, filled: Int32Array, target: number): Cell[] {
  const width = map.width
  const height = map.height
  const seen = new Uint8Array(width * height)
  const begin = start.y * width + start.x
  seen[begin] = 1
  const queue: number[] = [begin]
  const out: Cell[] = []
  while (queue.length > 0) {
    const at = queue.pop() as number
    const x = at % width
    const y = (at - x) / width
    out.push({ x, y })
    if (x > 0 && !seen[at - 1] && filled[at - 1] === target) {
      seen[at - 1] = 1
      queue.push(at - 1)
    }
    if (x + 1 < width && !seen[at + 1] && filled[at + 1] === target) {
      seen[at + 1] = 1
      queue.push(at + 1)
    }
    if (y > 0 && !seen[at - width] && filled[at - width] === target) {
      seen[at - width] = 1
      queue.push(at - width)
    }
    if (y + 1 < height && !seen[at + width] && filled[at + width] === target) {
      seen[at + width] = 1
      queue.push(at + width)
    }
  }
  return out
}

/**
 * 在单个图块图层上泛洪填充：与起点连通、且持有相同图块
 * （起点为空时则为空）的每个单元格都会被填充。在空白地图上点击油漆桶，
 * 会把整片空区域填上当前图块。网格是扁平的整数数组，
 * 因此大地图不必为每个
 * 单元格构建字符串键。
 */
export function floodCells(map: GameMap, layerId: string, start: Cell): Cell[] {
  const layer = findLayer(map, layerId)
  if (!layer) return []
  if (start.x < 0 || start.y < 0 || start.x >= map.width || start.y >= map.height) return []
  const width = map.width
  const filled = new Int32Array(width * map.height).fill(-1)
  for (const tile of layer.tiles) {
    if (tile.x < 0 || tile.y < 0 || tile.x >= width || tile.y >= map.height) continue
    filled[tile.y * width + tile.x] = tile.set * TILE_STRIDE + tile.tile
  }
  const target = filled[start.y * width + start.x]
  return floodRun(map, start, filled, target)
}

/** 该图层上已带有起点所持图块的每个单元格。 */
export function sameTileCells(map: GameMap, layerId: string, start: Cell): Cell[] {
  const layer = findLayer(map, layerId)
  if (!layer) return []
  const target = tileIndex(layer).get(`${start.x},${start.y}`)
  if (!target) return []
  return layer.tiles
    .filter((tile) => tile.set === target.set && tile.tile === target.tile)
    .map((tile) => ({ x: tile.x, y: tile.y }))
}

/** 在碰撞图层上泛洪填充：连通的实体或连通的清空。 */
export function floodCollisionCells(map: GameMap, start: Cell): Cell[] {
  const layer = map.layers.find((item) => item.type === 'collision')
  if (!layer) return []
  if (start.x < 0 || start.y < 0 || start.x >= map.width || start.y >= map.height) return []
  const width = map.width
  const solid = new Int32Array(width * map.height)
  for (const tile of layer.tiles) {
    if (tile.x < 0 || tile.y < 0 || tile.x >= width || tile.y >= map.height) continue
    solid[tile.y * width + tile.x] = 1
  }
  const target = solid[start.y * width + start.x]
  return floodRun(map, start, solid, target)
}

/**
 * 丢弃指向地图已不存在图集的单元格。存储层
 * 在校验地图时会做这件事；编辑器需要同样的规则，这样在地图
 * 还没有任何图集时绘制的单元格，就不会以后续添加的图集的图块 0
 * 身份重新出现。
 */
export function dropDanglingTiles(map: GameMap): GameMap {
  const layers = map.layers.map((layer) => {
    if (layer.type === 'collision' || layer.type === 'object') return layer
    const tiles = layer.tiles.filter((tile) => {
      const set = map.tilesets[tile.set]
      return Boolean(set) && tile.tile >= 0 && tile.tile < set.tileCount
    })
    const autotile = layer.autotile && map.tilesets[layer.autotile.set] ? layer.autotile : undefined
    if (tiles.length === layer.tiles.length && autotile === layer.autotile) return layer
    return { ...layer, tiles, autotile }
  })
  return { ...map, layers }
}

/**
 * 清空图块图层。没有任何图集的地图无法容纳有效单元格，
 * 因此其中找到的一切都是在第一个图集存在之前绘制的。
 */
export function clearTileCells(map: GameMap): GameMap {
  const layers = map.layers.map((layer) =>
    layer.type === 'collision' || layer.type === 'object'
      ? layer
      : { ...layer, tiles: [], autotile: undefined },
  )
  return { ...map, layers }
}
