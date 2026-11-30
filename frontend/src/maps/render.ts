import type { GameMap, MapLayer, MapObject, MapTile } from '../domain/types'
import { OBJECT_KIND_LABELS, objectDepth } from './model'

export interface Camera {
  /** 视口中心的坐标，以世界像素为单位。 */
  x: number
  y: number
  zoom: number
}

export interface ScreenRect {
  x0: number
  y0: number
  x1: number
  y1: number
}

export interface RenderState {
  map: GameMap
  camera: Camera
  width: number
  height: number
  images: ReadonlyMap<string, CanvasImageSource>
  grid: boolean
  hover: { x: number; y: number } | null
  /** 悬停光标的覆盖范围（格）与相对笔触格子的偏移；默认单格。 */
  hoverBox?: { w: number; h: number; ox: number; oy: number }
  rect: ScreenRect | null
  selectedObjectId: string | null
  player: { x: number; y: number } | null
  preview: boolean
  /** 只输出场景图像：透明底、不含碰撞/选择/文字等编辑标记。 */
  artworkOnly?: boolean
  /** 拖边缘扩画布的实时预览（格）。只影响绘制，不修改地图数据。 */
  previewEdges?: { top: number; right: number; bottom: number; left: number }
}

const SELECT_COLOR = '#6ec6e8'
const COLLISION_COLOR = 'rgba(214, 84, 84, 0.45)'

/** 深色透明棋盘格，标明地图里没有画瓦片的格子。按上下文缓存，
 *  避免切换画布后复用跨上下文的 pattern。 */
const darkCheckers = new WeakMap<CanvasRenderingContext2D, CanvasPattern>()
function fillTransparentBackdrop(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
): void {
  const darkChecker = darkCheckers.get(ctx)
  if (!darkChecker && typeof ctx.createPattern === 'function') {
    const tile = document.createElement('canvas')
    tile.width = 16
    tile.height = 16
    const paint = tile.getContext('2d')
    if (paint) {
      paint.fillStyle = '#121922'
      paint.fillRect(0, 0, 16, 16)
      paint.fillStyle = '#18212c'
      paint.fillRect(0, 0, 8, 8)
      paint.fillRect(8, 8, 8, 8)
    }
    const created = ctx.createPattern(tile, 'repeat')
    if (created) darkCheckers.set(ctx, created)
  }
  ctx.fillStyle = darkCheckers.get(ctx) ?? '#121922'
  ctx.fillRect(x, y, w, h)
}

export function screenToWorld(camera: Camera, width: number, height: number, sx: number, sy: number) {
  return {
    x: (sx - width / 2) / camera.zoom + camera.x,
    y: (sy - height / 2) / camera.zoom + camera.y,
  }
}

export function worldToCell(map: GameMap, worldX: number, worldY: number) {
  return { x: Math.floor(worldX / map.tileSize), y: Math.floor(worldY / map.tileSize) }
}

/** 等距地图固定 2:1 菱形：宽 2×tileSize，高 tileSize。 */
export function isIsometricMap(map: GameMap): boolean {
  return map.orientation === 'isometric'
}

export function isoCellSize(map: GameMap): { width: number; height: number } {
  return { width: map.tileSize * 2, height: map.tileSize }
}

/** 格子中心的世界坐标；z 为地形高度层级。 */
export function isoCellCenter(map: GameMap, x: number, y: number, level = 0): { x: number; y: number } {
  const { width, height } = isoCellSize(map)
  return {
    x: (x - y) * (width / 2),
    y: (x + y) * (height / 2) - level * map.settings.heightStep,
  }
}

/** 地图在世界坐标中的包围盒，供相机适配与边界绘制使用。 */
export function mapWorldRect(map: GameMap): { minX: number; minY: number; width: number; height: number } {
  if (!isIsometricMap(map)) {
    return { minX: 0, minY: 0, width: map.width * map.tileSize, height: map.height * map.tileSize }
  }
  const { width, height } = isoCellSize(map)
  let maxLevel = 0
  for (const item of map.heights ?? []) if (item.level > maxLevel) maxLevel = item.level
  const lift = maxLevel * map.settings.heightStep
  const minX = -(map.height * width) / 2
  const maxX = (map.width * width) / 2
  const minY = -height / 2 - lift
  const maxY = ((map.width + map.height - 1) * height) / 2
  return { minX, minY, width: maxX - minX, height: maxY - minY }
}

function pointInDiamond(px: number, py: number, cx: number, cy: number, halfW: number, halfH: number): boolean {
  return Math.abs(px - cx) / halfW + Math.abs(py - cy) / halfH <= 1
}

/**
 * 等距拾取：先按地面反投影得到近似格，再检查附近格子“抬高后的顶面”
 * 是否包含该点，优先命中层级更高、距离更近的格子。
 */
export function isoCellAt(map: GameMap, worldX: number, worldY: number) {
  const { width, height } = isoCellSize(map)
  const halfW = width / 2
  const halfH = height / 2
  const u = worldX / halfW
  const v = worldY / halfH
  const baseX = Math.round((v + u) / 2)
  const baseY = Math.round((v - u) / 2)
  const index = new Map<string, number>()
  let maxLevel = 0
  for (const item of map.heights ?? []) {
    if (item.level <= 0) continue
    index.set(`${item.x},${item.y}`, item.level)
    if (item.level > maxLevel) maxLevel = item.level
  }
  // 抬升越多，顶面在屏幕上偏移越大，候选半径也要覆盖整个高度范围。
  const radius = 2 + Math.ceil((maxLevel * map.settings.heightStep) / halfH)
  let best: { x: number; y: number } | null = null
  let bestLevel = -1
  let bestDistance = Infinity
  for (let dy = -radius; dy <= radius; dy += 1) {
    for (let dx = -radius; dx <= radius; dx += 1) {
      const x = baseX + dx
      const y = baseY + dy
      if (x < 0 || y < 0 || x >= map.width || y >= map.height) continue
      const level = index.get(`${x},${y}`) ?? 0
      // 直接与抬高后的顶面中心比较：点击高处地形时命中的是它的顶面。
      const center = isoCellCenter(map, x, y, level)
      if (!pointInDiamond(worldX, worldY, center.x, center.y, halfW, halfH)) continue
      const distance = Math.abs(worldX - center.x) + Math.abs(worldY - center.y)
      if (level > bestLevel || (level === bestLevel && distance < bestDistance)) {
        best = { x, y }
        bestLevel = level
        bestDistance = distance
      }
    }
  }
  return best ?? { x: baseX, y: baseY }
}

function drawTileLayer(
  ctx: CanvasRenderingContext2D,
  state: RenderState,
  layer: MapLayer,
  originX: number,
  originY: number,
  viewWidth: number,
  viewHeight: number,
): void {
  const { map, camera, images } = state
  if (!layer.visible) return
  const zoom = camera.zoom
  const heightStep = map.settings.heightStep
  const elevation = layer.elevation * heightStep

  const left = (0 - originX) / zoom
  const top = (0 - originY) / zoom + elevation
  const right = (state.width - originX) / zoom
  const bottom = (state.height - originY) / zoom + elevation
  const minX = Math.max(0, Math.floor(left / map.tileSize) - 1)
  const maxX = Math.min(viewWidth - 1, Math.ceil(right / map.tileSize) + 1)
  const minY = Math.max(0, Math.floor(top / map.tileSize) - 1)
  const maxY = Math.min(viewHeight - 1, Math.ceil(bottom / map.tileSize) + 1)

  ctx.globalAlpha = layer.opacity
  ctx.imageSmoothingEnabled = false
  // 每个图块每帧取一个值：间距、抬升步长与共用的缩放。
  const pixelSize = map.tileSize * zoom
  for (const tile of layer.tiles) {
    if (tile.x < minX || tile.x > maxX || tile.y < minY || tile.y > maxY) continue
    const set = map.tilesets[tile.set]
    if (!set) continue
    const image = images.get(set.assetId)
    if (!image) continue
    const col = tile.tile % set.columns
    const row = Math.floor(tile.tile / set.columns)
    const dx = originX + tile.x * pixelSize
    const dy = originY + (tile.y * map.tileSize - elevation) * zoom
    const rotate = ((tile.rotate ?? 0) * Math.PI) / 180
    const flipH = tile.flipH ?? false
    const flipV = tile.flipV ?? false
    if (rotate === 0 && !flipH && !flipV) {
      ctx.drawImage(image, col * set.tileSize, row * set.tileSize, set.tileSize, set.tileSize, dx, dy, pixelSize, pixelSize)
      continue
    }
    ctx.save()
    ctx.translate(dx + pixelSize / 2, dy + pixelSize / 2)
    ctx.rotate(rotate)
    ctx.scale(flipH ? -1 : 1, flipV ? -1 : 1)
    ctx.drawImage(
      image,
      col * set.tileSize,
      row * set.tileSize,
      set.tileSize,
      set.tileSize,
      -pixelSize / 2,
      -pixelSize / 2,
      pixelSize,
      pixelSize,
    )
    ctx.restore()
  }
  ctx.globalAlpha = 1
}

/**
 * 光图层同样用图集图块绘制，但显示为叠加在场景之上的发光，
 * `screen` 让地图保持可读，而重叠的光图块会互相提亮；
 * 隐藏该图层会立即去掉这一效果。
 */
function drawLightLayers(
  ctx: CanvasRenderingContext2D,
  state: RenderState,
  originX: number,
  originY: number,
  viewWidth: number,
  viewHeight: number,
): void {
  const { map, camera, images } = state
  const zoom = camera.zoom
  const heightStep = map.settings.heightStep
  const left = (0 - originX) / zoom
  const right = (state.width - originX) / zoom

  for (const layer of map.layers) {
    if (layer.type !== 'light' || !layer.visible || layer.opacity <= 0) continue
    const elevation = layer.elevation * heightStep
    const top = (0 - originY) / zoom + elevation
    const bottom = (state.height - originY) / zoom + elevation
    const minX = Math.max(0, Math.floor(left / map.tileSize) - 1)
    const maxX = Math.min(viewWidth - 1, Math.ceil(right / map.tileSize) + 1)
    const minY = Math.max(0, Math.floor(top / map.tileSize) - 1)
    const maxY = Math.min(viewHeight - 1, Math.ceil(bottom / map.tileSize) + 1)
    ctx.save()
    ctx.globalCompositeOperation = 'screen'
    ctx.globalAlpha = layer.opacity
    ctx.imageSmoothingEnabled = false
    for (const tile of layer.tiles) {
      if (tile.x < minX || tile.x > maxX || tile.y < minY || tile.y > maxY) continue
      const dx = originX + tile.x * map.tileSize * zoom
      const dy = originY + (tile.y * map.tileSize - elevation) * zoom
      const size = map.tileSize * zoom
      const set = map.tilesets[tile.set]
      const image = set ? images.get(set.assetId) : null
      if (!set || !image) continue
      const col = tile.tile % set.columns
      const row = Math.floor(tile.tile / set.columns)
      ctx.drawImage(
        image,
        col * set.tileSize,
        row * set.tileSize,
        set.tileSize,
        set.tileSize,
        dx,
        dy,
        size,
        size,
      )
    }
    ctx.restore()
  }
}

function drawCollision(
  ctx: CanvasRenderingContext2D,
  state: RenderState,
  originX: number,
  originY: number,
): void {
  const layer = state.map.layers.find((item) => item.type === 'collision')
  if (!layer || !layer.visible) return
  const size = state.map.tileSize * state.camera.zoom
  ctx.fillStyle = COLLISION_COLOR
  for (const tile of layer.tiles) {
    ctx.fillRect(
      originX + tile.x * state.map.tileSize * state.camera.zoom,
      originY + tile.y * state.map.tileSize * state.camera.zoom,
      size,
      size,
    )
  }
}

function drawObject(
  ctx: CanvasRenderingContext2D,
  state: RenderState,
  object: MapObject,
  originX: number,
  originY: number,
  selected: boolean,
): void {
  const { map, camera } = state
  const zoom = camera.zoom
  const color = object.color || '#8b99ab'
  const elevation = object.elevation * map.settings.heightStep
  const x = originX + object.x * map.tileSize * zoom
  const y = originY + (object.y * map.tileSize - elevation) * zoom
  const w = object.w * map.tileSize * zoom
  const h = object.h * map.tileSize * zoom
  const artwork = object.assetId ? state.images.get(object.assetId) : null
  if (state.artworkOnly) {
    if (artwork) {
      ctx.imageSmoothingEnabled = false
      ctx.drawImage(artwork, x, y, w, h)
    }
    return
  }
  if (artwork) {
    const previous = ctx.imageSmoothingEnabled
    ctx.imageSmoothingEnabled = false
    ctx.drawImage(artwork, x, y, w, h)
    ctx.imageSmoothingEnabled = previous
    if (selected) {
      ctx.fillStyle = 'rgba(242, 184, 75, 0.18)'
      ctx.fillRect(x, y, w, h)
    }
  } else {
    ctx.fillStyle = color
    ctx.globalAlpha = selected ? 0.5 : 0.34
    ctx.fillRect(x, y, w, h)
    ctx.globalAlpha = 1
  }
  ctx.strokeStyle = selected ? SELECT_COLOR : color
  ctx.lineWidth = selected ? 2 : 1
  if (object.solid) ctx.setLineDash([4, 3])
  else ctx.setLineDash([])
  ctx.strokeRect(x + 0.5, y + 0.5, Math.max(1, w - 1), Math.max(1, h - 1))
  ctx.setLineDash([])
  if (zoom >= 1) {
    ctx.fillStyle = selected ? SELECT_COLOR : '#d5dde8'
    ctx.font = '11px ui-sans-serif, system-ui, sans-serif'
    ctx.textBaseline = 'bottom'
    const label = `${OBJECT_KIND_LABELS[object.kind]} · ${object.name}`
    ctx.fillText(label, x + 2, y - 2, Math.max(w, 60))
  }
}

function drawPlayer(
  ctx: CanvasRenderingContext2D,
  state: RenderState,
  originX: number,
  originY: number,
): void {
  if (!state.player) return
  const zoom = state.camera.zoom
  const size = state.map.tileSize * zoom
  const x = originX + state.player.x * zoom
  const y = originY + state.player.y * zoom
  ctx.fillStyle = 'rgba(110, 198, 232, 0.35)'
  ctx.beginPath()
  ctx.arc(x, y, size * 0.34, 0, Math.PI * 2)
  ctx.fill()
  ctx.strokeStyle = '#6ec6e8'
  ctx.lineWidth = 2
  ctx.stroke()
  ctx.fillStyle = '#e8f6ff'
  ctx.beginPath()
  ctx.arc(x, y - size * 0.18, size * 0.12, 0, Math.PI * 2)
  ctx.fill()
}

function roofShouldFade(state: RenderState): boolean {
  if (!state.preview || !state.player || !state.map.settings.roofFade) return false
  const cellX = Math.floor(state.player.x / state.map.tileSize)
  const cellY = Math.floor(state.player.y / state.map.tileSize)
  const roof = state.map.layers.find((layer) => layer.type === 'roof')
  if (!roof) return false
  return roof.tiles.some(
    (tile) => Math.abs(tile.x - cellX) <= 4 && Math.abs(tile.y - cellY) <= 4,
  )
}

/* ------------------------------------------------------------ 等距渲染 */

interface IsoFrame {
  state: RenderState
  index: Map<string, number>
  originX: number
  originY: number
  zoom: number
  isoW: number
  isoH: number
}

function isoLevel(index: Map<string, number>, x: number, y: number): number {
  return index.get(`${x},${y}`) ?? 0
}

function diamondPath(
  ctx: CanvasRenderingContext2D,
  cx: number,
  cy: number,
  halfW: number,
  halfH: number,
): void {
  ctx.beginPath()
  ctx.moveTo(cx, cy - halfH)
  ctx.lineTo(cx + halfW, cy)
  ctx.lineTo(cx, cy + halfH)
  ctx.lineTo(cx - halfW, cy)
  ctx.closePath()
}

/** 把图块裁进菱形并绘制；目标始终是 2:1 菱形。 */
function drawIsoTile(
  ctx: CanvasRenderingContext2D,
  image: CanvasImageSource,
  source: { x: number; y: number; width: number; height: number },
  cx: number,
  cy: number,
  isoW: number,
  isoH: number,
  zoom: number,
): void {
  const halfW = (isoW / 2) * zoom
  const halfH = (isoH / 2) * zoom
  ctx.save()
  diamondPath(ctx, cx, cy, halfW, halfH)
  ctx.clip()
  ctx.imageSmoothingEnabled = false
  ctx.drawImage(
    image,
    source.x,
    source.y,
    source.width,
    source.height,
    cx - halfW,
    cy - halfH,
    halfW * 2,
    halfH * 2,
  )
  ctx.restore()
}

/** 侧壁：把图块拉伸填充到平行四边形（p0→p1 为顶边，dy 为高度）。 */
function drawIsoSide(
  ctx: CanvasRenderingContext2D,
  image: CanvasImageSource,
  source: { x: number; y: number; width: number; height: number },
  p0: { x: number; y: number },
  p1: { x: number; y: number },
  dy: number,
): void {
  if (dy <= 0) return
  ctx.save()
  ctx.beginPath()
  ctx.moveTo(p0.x, p0.y)
  ctx.lineTo(p1.x, p1.y)
  ctx.lineTo(p1.x, p1.y + dy)
  ctx.lineTo(p0.x, p0.y + dy)
  ctx.closePath()
  ctx.clip()
  ctx.imageSmoothingEnabled = false
  ctx.transform(p1.x - p0.x, p1.y - p0.y, 0, dy, p0.x, p0.y)
  ctx.drawImage(image, source.x, source.y, source.width, source.height, 0, 0, 1, 1)
  ctx.restore()
}

function tileSource(map: GameMap, setIndex: number, tile: number) {
  const set = map.tilesets[setIndex]
  if (!set) return null
  const cellW = set.tileWidth || set.tileSize || map.tileSize
  const cellH = set.tileHeight || set.tileSize || map.tileSize
  const col = tile % set.columns
  const row = Math.floor(tile / set.columns)
  return { set, cellW, cellH, x: col * cellW, y: row * cellH, width: cellW, height: cellH }
}

function drawIsoGroundTile(
  ctx: CanvasRenderingContext2D,
  frame: IsoFrame,
  layer: MapLayer,
  tile: MapTile,
  extras: { elevation: number; drawSides: boolean },
): void {
  const { state, index, originX, originY, zoom, isoW, isoH } = frame
  const map = state.map
  const source = tileSource(map, tile.set, tile.tile)
  if (!source) return
  const image = state.images.get(source.set.assetId)
  if (!image) return
  const level = isoLevel(index, tile.x, tile.y) + extras.elevation
  const cx = originX + (tile.x - tile.y) * (isoW / 2) * zoom
  const cy = originY + ((tile.x + tile.y) * (isoH / 2) - level * map.settings.heightStep) * zoom
  const halfW = (isoW / 2) * zoom
  const halfH = (isoH / 2) * zoom

  if (extras.drawSides) {
    const terrain = isoLevel(index, tile.x, tile.y)
    const stepPx = map.settings.heightStep * zoom
    const sideTile = source.set.sideTile
    const sideSource = sideTile !== undefined ? tileSource(map, tile.set, sideTile) : source
    const sideImage = sideSource ? state.images.get(sideSource.set.assetId) : image
    const left = { x: cx - halfW, y: cy }
    const bottom = { x: cx, y: cy + halfH }
    const right = { x: cx + halfW, y: cy }
    // +y 邻格（左前面）
    const south = isoLevel(index, tile.x, tile.y + 1)
    if (terrain > south && sideSource && sideImage) {
      drawIsoSide(ctx, sideImage, sideSource, left, bottom, (terrain - south) * stepPx)
    }
    // +x 邻格（右前面）
    const east = isoLevel(index, tile.x + 1, tile.y)
    if (terrain > east && sideSource && sideImage) {
      drawIsoSide(ctx, sideImage, sideSource, bottom, right, (terrain - east) * stepPx)
    }
  }

  drawIsoTileWithFlip(ctx, image, source, cx, cy, isoW, isoH, zoom, tile)
}

/** 等距图块支持翻转/旋转：在裁剪后的菱形内应用变换。 */
function drawIsoTileWithFlip(
  ctx: CanvasRenderingContext2D,
  image: CanvasImageSource,
  source: { x: number; y: number; width: number; height: number },
  cx: number,
  cy: number,
  isoW: number,
  isoH: number,
  zoom: number,
  tile: MapTile,
): void {
  const flipH = tile.flipH ?? false
  const flipV = tile.flipV ?? false
  const rotate = tile.rotate ?? 0
  if (!flipH && !flipV && rotate === 0) {
    drawIsoTile(ctx, image, source, cx, cy, isoW, isoH, zoom)
    return
  }
  const halfW = (isoW / 2) * zoom
  const halfH = (isoH / 2) * zoom
  ctx.save()
  diamondPath(ctx, cx, cy, halfW, halfH)
  ctx.clip()
  ctx.translate(cx, cy)
  ctx.rotate((rotate * Math.PI) / 180)
  ctx.scale(flipH ? -1 : 1, flipV ? -1 : 1)
  ctx.imageSmoothingEnabled = false
  ctx.drawImage(
    image,
    source.x,
    source.y,
    source.width,
    source.height,
    -halfW,
    -halfH,
    halfW * 2,
    halfH * 2,
  )
  ctx.restore()
}

function drawIsoObject(ctx: CanvasRenderingContext2D, frame: IsoFrame, object: MapObject): void {
  const { state, index, originX, originY, zoom, isoW, isoH } = frame
  const map = state.map
  const anchorX = object.x + object.w / 2
  const anchorY = object.y + object.h
  const terrain = isoLevel(index, Math.floor(anchorX), Math.max(0, Math.floor(anchorY - 0.001)))
  const level = terrain + object.elevation
  const cx = originX + (anchorX - anchorY) * (isoW / 2) * zoom
  const cy = originY + ((anchorX + anchorY) * (isoH / 2) - level * map.settings.heightStep) * zoom
  const w = object.w * map.tileSize * zoom
  const h = object.h * map.tileSize * zoom
  const artwork = object.assetId ? state.images.get(object.assetId) : null
  const selected = object.id === state.selectedObjectId
  if (state.artworkOnly) {
    if (artwork) {
      ctx.imageSmoothingEnabled = false
      ctx.drawImage(artwork, cx - w / 2, cy - h, w, h)
    }
    return
  }
  if (artwork) {
    ctx.imageSmoothingEnabled = false
    ctx.drawImage(artwork, cx - w / 2, cy - h, w, h)
    if (selected) {
      ctx.fillStyle = 'rgba(242, 184, 75, 0.18)'
      ctx.fillRect(cx - w / 2, cy - h, w, h)
    }
  } else {
    ctx.fillStyle = object.color || '#8b99ab'
    ctx.globalAlpha = selected ? 0.5 : 0.34
    ctx.fillRect(cx - w / 2, cy - h, w, h)
    ctx.globalAlpha = 1
  }
  ctx.strokeStyle = selected ? SELECT_COLOR : (object.color || '#8b99ab')
  ctx.lineWidth = selected ? 2 : 1
  ctx.setLineDash(object.solid ? [4, 3] : [])
  ctx.strokeRect(cx - w / 2 + 0.5, cy - h + 0.5, Math.max(1, w - 1), Math.max(1, h - 1))
  ctx.setLineDash([])
  if (zoom >= 1) {
    ctx.fillStyle = selected ? SELECT_COLOR : '#d5dde8'
    ctx.font = '11px ui-sans-serif, system-ui, sans-serif'
    ctx.textBaseline = 'bottom'
    ctx.fillText(`${OBJECT_KIND_LABELS[object.kind]} · ${object.name}`, cx - w / 2 + 2, cy - h - 2, Math.max(w, 60))
  }
}

function drawIsoMap(ctx: CanvasRenderingContext2D, state: RenderState): void {
  const { map, camera, width, height } = state
  const zoom = camera.zoom
  const { width: isoW, height: isoH } = isoCellSize(map)
  const originX = width / 2 - camera.x * zoom
  const originY = height / 2 - camera.y * zoom
  const frame: IsoFrame = {
    state,
    index: new Map(map.heights?.map((item) => [`${item.x},${item.y}`, item.level]) ?? []),
    originX,
    originY,
    zoom,
    isoW,
    isoH,
  }
  ctx.clearRect(0, 0, width, height)
  if (!state.artworkOnly) {
    ctx.fillStyle = '#0b1118'
    ctx.fillRect(0, 0, width, height)
  }

  // 地形、装饰与对象按投影深度混排：越靠前的格子/对象越晚绘制，
  // 高台能正确遮挡它后面的对象，前方对象也能压住高台边缘。
  const items: Array<{ depth: number; order: number; draw: () => void }> = []
  const visibleLayers = map.layers.filter(
    (layer) => layer.type !== 'collision' && layer.type !== 'roof' && layer.type !== 'light' && layer.type !== 'object',
  )
  visibleLayers.forEach((layer, order) => {
    if (!layer.visible) return
    for (const tile of layer.tiles) {
      items.push({
        depth: tile.x + tile.y,
        order,
        draw: () => {
          ctx.globalAlpha = layer.opacity
          drawIsoGroundTile(ctx, frame, layer, tile, {
            elevation: layer.elevation,
            drawSides: layer.type === 'ground',
          })
          ctx.globalAlpha = 1
        },
      })
    }
  })
  const objectLayer = map.layers.find((layer) => layer.type === 'object')
  if (objectLayer?.visible !== false) {
    for (const object of map.objects) {
      items.push({
        depth: object.x + object.w / 2 + object.y + object.h,
        order: 1000,
        draw: () => drawIsoObject(ctx, frame, object),
      })
    }
  }
  items.sort((a, b) => a.depth - b.depth || a.order - b.order)
  for (const item of items) item.draw()

  if (!state.artworkOnly) drawIsoPlayer(ctx, frame)

  const roof = map.layers.find((layer) => layer.type === 'roof')
  if (roof?.visible) {
    ctx.globalAlpha = roof.opacity
    const tiles = [...roof.tiles].sort((a, b) => a.x + a.y - (b.x + b.y) || a.x - b.x)
    for (const tile of tiles) {
      drawIsoGroundTile(ctx, frame, roof, tile, { elevation: roof.elevation, drawSides: false })
    }
    ctx.globalAlpha = 1
  }

  for (const layer of map.layers) {
    if (layer.type !== 'light' || !layer.visible || layer.opacity <= 0) continue
    ctx.save()
    ctx.globalCompositeOperation = 'screen'
    for (const tile of layer.tiles) {
      const source = tileSource(map, tile.set, tile.tile)
      const image = source ? state.images.get(source.set.assetId) : null
      if (!source || !image) continue
      const level = isoLevel(frame.index, tile.x, tile.y) + layer.elevation
      const cx = originX + (tile.x - tile.y) * (isoW / 2) * zoom
      const cy = originY + ((tile.x + tile.y) * (isoH / 2) - level * map.settings.heightStep) * zoom
      ctx.globalAlpha = layer.opacity
      drawIsoTile(ctx, image, source, cx, cy, isoW, isoH, zoom)
    }
    ctx.restore()
  }

  if (state.artworkOnly) return

  const collision = map.layers.find((layer) => layer.type === 'collision')
  if (collision?.visible) {
    ctx.fillStyle = COLLISION_COLOR
    for (const tile of collision.tiles) {
      const level = isoLevel(frame.index, tile.x, tile.y)
      const cx = originX + (tile.x - tile.y) * (isoW / 2) * zoom
      const cy = originY + ((tile.x + tile.y) * (isoH / 2) - level * map.settings.heightStep) * zoom
      diamondPath(ctx, cx, cy, (isoW / 2) * zoom, (isoH / 2) * zoom)
      ctx.fill()
    }
  }

  if (state.grid && isoH * zoom >= 6) {
    ctx.strokeStyle = 'rgba(160, 190, 220, 0.14)'
    ctx.lineWidth = 1
    for (let y = 0; y < map.height; y += 1) {
      for (let x = 0; x < map.width; x += 1) {
        const level = isoLevel(frame.index, x, y)
        const cx = originX + (x - y) * (isoW / 2) * zoom
        const cy = originY + ((x + y) * (isoH / 2) - level * map.settings.heightStep) * zoom
        diamondPath(ctx, cx, cy, (isoW / 2) * zoom, (isoH / 2) * zoom)
        ctx.stroke()
      }
    }
  }

  if (state.hover) {
    const level = isoLevel(frame.index, state.hover.x, state.hover.y)
    const cx = originX + (state.hover.x - state.hover.y) * (isoW / 2) * zoom
    const cy = originY + ((state.hover.x + state.hover.y) * (isoH / 2) - level * map.settings.heightStep) * zoom
    ctx.strokeStyle = 'rgba(110, 198, 232, 0.9)'
    ctx.lineWidth = 1.5
    diamondPath(ctx, cx, cy, (isoW / 2) * zoom, (isoH / 2) * zoom)
    ctx.stroke()
  }

  if (state.rect) {
    const x0 = Math.min(state.rect.x0, state.rect.x1)
    const x1 = Math.max(state.rect.x0, state.rect.x1)
    const y0 = Math.min(state.rect.y0, state.rect.y1)
    const y1 = Math.max(state.rect.y0, state.rect.y1)
    ctx.fillStyle = 'rgba(110, 198, 232, 0.18)'
    ctx.strokeStyle = SELECT_COLOR
    ctx.lineWidth = 1.5
    for (let y = y0; y <= y1; y += 1) {
      for (let x = x0; x <= x1; x += 1) {
        const level = isoLevel(frame.index, x, y)
        const cx = originX + (x - y) * (isoW / 2) * zoom
        const cy = originY + ((x + y) * (isoH / 2) - level * map.settings.heightStep) * zoom
        diamondPath(ctx, cx, cy, (isoW / 2) * zoom, (isoH / 2) * zoom)
        ctx.fill()
        ctx.stroke()
      }
    }
  }

  // 地图外轮廓：四个方向最外侧格子的菱形顶点。
  const top = isoCellCenter(map, 0, 0)
  const right = isoCellCenter(map, map.width - 1, 0)
  const bottom = isoCellCenter(map, map.width - 1, map.height - 1)
  const left = isoCellCenter(map, 0, map.height - 1)
  const project = (point: { x: number; y: number }) => ({
    x: originX + point.x * zoom,
    y: originY + point.y * zoom,
  })
  const corners = {
    t: project({ x: top.x, y: top.y - isoH / 2 }),
    r: project({ x: right.x + isoW / 2, y: right.y }),
    b: project({ x: bottom.x, y: bottom.y + isoH / 2 }),
    l: project({ x: left.x - isoW / 2, y: left.y }),
  }
  ctx.strokeStyle = 'rgba(110, 198, 232, 0.35)'
  ctx.lineWidth = 1
  ctx.beginPath()
  ctx.moveTo(corners.t.x, corners.t.y)
  ctx.lineTo(corners.r.x, corners.r.y)
  ctx.lineTo(corners.b.x, corners.b.y)
  ctx.lineTo(corners.l.x, corners.l.y)
  ctx.closePath()
  ctx.stroke()
}

function drawIsoPlayer(ctx: CanvasRenderingContext2D, frame: IsoFrame): void {
  const { state, index, originX, originY, zoom, isoW, isoH } = frame
  const player = state.player
  if (!player) return
  const map = state.map
  const cellX = Math.floor(player.x / map.tileSize)
  const cellY = Math.floor(player.y / map.tileSize)
  const level = isoLevel(index, cellX, cellY)
  const cx = originX + (cellX - cellY) * (isoW / 2) * zoom
  const cy = originY + ((cellX + cellY) * (isoH / 2) - level * map.settings.heightStep) * zoom
  const size = map.tileSize * zoom
  ctx.fillStyle = 'rgba(110, 198, 232, 0.35)'
  ctx.beginPath()
  ctx.arc(cx, cy - size * 0.1, size * 0.34, 0, Math.PI * 2)
  ctx.fill()
  ctx.strokeStyle = '#6ec6e8'
  ctx.lineWidth = 2
  ctx.stroke()
  ctx.fillStyle = '#e8f6ff'
  ctx.beginPath()
  ctx.arc(cx, cy - size * 0.28, size * 0.12, 0, Math.PI * 2)
  ctx.fill()
}

export function drawMap(ctx: CanvasRenderingContext2D, state: RenderState): void {
  if (isIsometricMap(state.map)) {
    drawIsoMap(ctx, state)
    return
  }
  const { map, camera, width, height } = state
  const zoom = camera.zoom
  // 拖边缘扩画布时按预览尺寸绘制，地图数据本身不变。
  const pe = state.previewEdges ?? { top: 0, right: 0, bottom: 0, left: 0 }
  const pixel = map.tileSize * zoom
  const originX = width / 2 - camera.x * zoom - pe.left * pixel
  const originY = height / 2 - camera.y * zoom - pe.top * pixel
  const viewWidth = map.width + pe.left + pe.right
  const viewHeight = map.height + pe.top + pe.bottom
  const worldW = viewWidth * map.tileSize
  const worldH = viewHeight * map.tileSize

  ctx.clearRect(0, 0, width, height)
  if (!state.artworkOnly) {
    ctx.fillStyle = '#0b1118'
    ctx.fillRect(0, 0, width, height)
    // 棋盘格只是编辑器显示底板，不能烘焙进 AI 输入或场景预览。
    fillTransparentBackdrop(ctx, originX, originY, worldW * zoom, worldH * zoom)
  }

  const roof = map.layers.find((layer) => layer.type === 'roof')
  for (const layer of map.layers) {
    if (layer.type === 'collision' || layer.type === 'roof' || layer.type === 'light') continue
    if (layer.type === 'object') continue
    drawTileLayer(ctx, state, layer, originX, originY, viewWidth, viewHeight)
  }

  const objectLayer = map.layers.find((layer) => layer.type === 'object')
  if (objectLayer?.visible !== false) {
    const entries: Array<{ depth: number; object: MapObject }> = map.objects.map((object) => ({
      depth: objectDepth(object, map),
      object,
    }))
    entries.sort((a, b) => a.depth - b.depth)
    for (const entry of entries) {
      drawObject(ctx, state, entry.object, originX, originY, entry.object.id === state.selectedObjectId)
    }
  }

  if (!state.artworkOnly) drawPlayer(ctx, state, originX, originY)

  if (roof) {
    const faded = roofShouldFade(state)
    const opacity = faded ? 0.32 : roof.opacity
    const offset = roof.elevation * map.settings.heightStep
    ctx.globalAlpha = opacity
    if (roof.visible) {
      for (const tile of roof.tiles) {
        const set = map.tilesets[tile.set]
        const image = set ? state.images.get(set.assetId) : null
        if (!set || !image) continue
        const col = tile.tile % set.columns
        const row = Math.floor(tile.tile / set.columns)
        const size = map.tileSize * zoom
        ctx.drawImage(
          image,
          col * set.tileSize,
          row * set.tileSize,
          set.tileSize,
          set.tileSize,
          originX + tile.x * map.tileSize * zoom,
          originY + (tile.y * map.tileSize - offset) * zoom,
          size,
          size,
        )
      }
    }
    ctx.globalAlpha = 1
  }

  drawLightLayers(ctx, state, originX, originY, viewWidth, viewHeight)
  if (state.artworkOnly) return
  drawCollision(ctx, state, originX, originY)

  // 小于约 6 屏幕像素的单元格会让网格变成一片实色。
  if (state.grid && map.tileSize * zoom >= 6) {
    const size = map.tileSize * zoom
    ctx.strokeStyle = 'rgba(160, 190, 220, 0.14)'
    ctx.lineWidth = 1
    ctx.beginPath()
    const startX = Math.max(0, Math.floor((0 - originX) / size))
    const endX = Math.min(viewWidth, Math.ceil((width - originX) / size))
    const startY = Math.max(0, Math.floor((0 - originY) / size))
    const endY = Math.min(viewHeight, Math.ceil((height - originY) / size))
    for (let x = startX; x <= endX; x += 1) {
      const sx = Math.round(originX + x * size) + 0.5
      ctx.moveTo(sx, Math.max(0, originY))
      ctx.lineTo(sx, Math.min(height, originY + worldH * zoom))
    }
    for (let y = startY; y <= endY; y += 1) {
      const sy = Math.round(originY + y * size) + 0.5
      ctx.moveTo(Math.max(0, originX), sy)
      ctx.lineTo(Math.min(width, originX + worldW * zoom), sy)
    }
    ctx.stroke()
  }

  if (state.hover) {
    const size = map.tileSize * zoom
    const box = state.hoverBox ?? { w: 1, h: 1, ox: 0, oy: 0 }
    // 光标框只显示真正会落笔的部分，边缘外不画。
    const left = state.hover.x + box.ox
    const top = state.hover.y + box.oy
    const cellX = Math.max(0, left)
    const cellY = Math.max(0, top)
    const cellW = Math.min(map.width, left + box.w) - cellX
    const cellH = Math.min(map.height, top + box.h) - cellY
    if (cellW > 0 && cellH > 0) {
      ctx.strokeStyle = 'rgba(110, 198, 232, 0.9)'
      ctx.lineWidth = 1.5
      ctx.strokeRect(
        originX + cellX * size + 0.5,
        originY + cellY * size + 0.5,
        cellW * size - 1,
        cellH * size - 1,
      )
    }
  }

  if (state.rect) {
    const size = map.tileSize * zoom
    const x = Math.min(state.rect.x0, state.rect.x1)
    const y = Math.min(state.rect.y0, state.rect.y1)
    const w = (Math.abs(state.rect.x1 - state.rect.x0) + 1) * size
    const h = (Math.abs(state.rect.y1 - state.rect.y0) + 1) * size
    ctx.fillStyle = 'rgba(110, 198, 232, 0.18)'
    ctx.fillRect(originX + x * size, originY + y * size, w, h)
    ctx.strokeStyle = SELECT_COLOR
    ctx.lineWidth = 1.5
    ctx.strokeRect(originX + x * size + 0.5, originY + y * size + 0.5, w - 1, h - 1)
  }

  ctx.strokeStyle = 'rgba(110, 198, 232, 0.35)'
  ctx.lineWidth = 1
  ctx.strokeRect(originX + 0.5, originY + 0.5, worldW * zoom - 1, worldH * zoom - 1)

  // 拖边缘扩画布：四条边上各画一个胶囊把手，提示这里可以拖动。
  // 拖动中把手跟随预览边界移动，并换成强调色。
  const active = state.previewEdges
  const w = worldW * zoom
  const h = worldH * zoom
  const cx = originX + w / 2
  const cy = originY + h / 2
  const grip = 18
  const thick = 4
  ctx.fillStyle = active ? '#f2b84b' : 'rgba(196, 216, 236, 0.85)'
  ctx.strokeStyle = 'rgba(11, 17, 24, 0.85)'
  ctx.lineWidth = 1
  const capsule = (x: number, y: number, horizontal: boolean) => {
    const gw = horizontal ? grip : thick
    const gh = horizontal ? thick : grip
    const left = x - gw / 2
    const top = y - gh / 2
    ctx.beginPath()
    ctx.roundRect?.(left, top, gw, gh, thick / 2)
    ctx.fill()
    ctx.stroke()
  }
  capsule(cx, originY, true)
  capsule(cx, originY + h, true)
  capsule(originX, cy, false)
  capsule(originX + w, cy, false)
}
