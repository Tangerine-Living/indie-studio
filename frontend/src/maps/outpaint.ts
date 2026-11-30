/**
 * 供地图 AI 使用的图生图扩边输入。地图以每图素一个像素渲染，
 * 并用边缘像素的钳制值做填充以提供上下文，同时配上
 * 一张标记新边框及一个图块重叠区的遮罩。纯画布操作，
 * 因此不涉及地图页面的状态。
 */
import type { GameMap } from '../domain/types'
import type { MapEdges } from './model'
import { drawMap } from './render'

export interface OutpaintFrames {
  /** 填充后的锚定图像，以 PNG data URL 形式给出。 */
  base: string
  /** 白色表示提供方可以重绘，黑色表示必须保留像素。 */
  mask: string
  width: number
  height: number
}

/** 原始 PNG 字节直接交给 Go，避免 Canvas 重编码改变半透明颜色或色彩空间。 */
export async function readOutpaintPNG(url: string): Promise<string> {
  const response = await fetch(url)
  if (!response.ok) throw new Error('无法读取扩边结果图片')
  const bytes = new Uint8Array(await response.arrayBuffer())
  const signature = [137, 80, 78, 71, 13, 10, 26, 10]
  if (!signature.every((byte, index) => bytes[index] === byte)) throw new Error('扩边结果不是有效的 PNG 图片')
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(new Error('无法读取扩边结果图片'))
    reader.readAsDataURL(new Blob([bytes], { type: 'image/png' }))
  })
}

/**
 * 地图整图渲染上限：与 Go 拼接后端的限制保持一致（单边 8192、总面积 1600 万像素）。
 * 此前前端写死 2048，导致拼接后刚超过 2048 的地图就被拒绝。
 */
export const MAP_RENDER_MAX_SIDE = 8192
export const MAP_RENDER_MAX_PIXELS = 16 * 1024 * 1024

/** 返回无法渲染的原因；可渲染时返回 null。方便在不创建画布的情况下校验。 */
export function mapRenderSizeProblem(width: number, height: number): string | null {
  if (!Number.isInteger(width) || !Number.isInteger(height) || width <= 0 || height <= 0) {
    return '地图尺寸无效'
  }
  if (width > MAP_RENDER_MAX_SIDE || height > MAP_RENDER_MAX_SIDE) {
    return `地图渲染尺寸 ${width}×${height} 超过单边 ${MAP_RENDER_MAX_SIDE}px 上限`
  }
  if (width * height > MAP_RENDER_MAX_PIXELS) {
    return `地图渲染尺寸 ${width}×${height} 超过 ${Math.round(MAP_RENDER_MAX_PIXELS / 1e6)} 百万像素上限`
  }
  return null
}

/** 按精确像素尺寸渲染地图，不包含任何编辑器叠加层。 */
export function renderMapPixels(
  map: GameMap,
  images: ReadonlyMap<string, CanvasImageSource>,
): HTMLCanvasElement | null {
  // 等距地图的像素输出与分块几何尚未实现，明确拒绝而不是返回错误画面。
  if (map.orientation === 'isometric') return null
  const width = map.width * map.tileSize
  const height = map.height * map.tileSize
  if (mapRenderSizeProblem(width, height)) return null
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  drawMap(ctx, {
    map,
    camera: { x: width / 2, y: height / 2, zoom: 1 },
    width,
    height,
    images,
    grid: false,
    hover: null,
    rect: null,
    selectedObjectId: null,
    player: null,
    preview: false,
    artworkOnly: true,
  })
  return canvas
}

/** 按给定的扩展量构建填充后的基础图像及其遮罩。 */
export function buildOutpaintFrames(
  map: GameMap,
  images: ReadonlyMap<string, CanvasImageSource>,
  edges: MapEdges,
): OutpaintFrames | null {
  // 在分配画布前验证，避免巨大地图导致无界内存分配。
  const widthPx = (map.width + edges.left + edges.right) * map.tileSize
  const heightPx = (map.height + edges.top + edges.bottom) * map.tileSize
  if (Object.values(edges).some((edge) => !Number.isInteger(edge) || edge < 0 || edge > 256) ||
      !Number.isInteger(widthPx) || !Number.isInteger(heightPx) ||
      widthPx < 64 || heightPx < 64 || widthPx > 2048 || heightPx > 2048) return null
  const rendered = renderMapPixels(map, images)
  if (!rendered) return null
  const tile = map.tileSize
  const oldW = rendered.width
  const oldH = rendered.height
  const topH = edges.top * tile
  const bottomH = edges.bottom * tile
  const leftW = edges.left * tile
  const rightW = edges.right * tile
  const width = oldW + leftW + rightW
  const height = oldH + topH + bottomH

  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.imageSmoothingEnabled = false
  ctx.drawImage(rendered, leftW, topH)
  // 把最外层像素钳制进新的带状区域，让模型看到相同的
  // 颜色，从而能继续延伸。
  const probe = document.createElement('canvas')
  probe.width = 1
  probe.height = 1
  const probeCtx = probe.getContext('2d')
  const edgeColor = (x: number, y: number) => {
    if (!probeCtx) return '#111a24'
    probeCtx.clearRect(0, 0, 1, 1)
    probeCtx.drawImage(rendered, x, y, 1, 1, 0, 0, 1, 1)
    const data = probeCtx.getImageData(0, 0, 1, 1).data
    return `rgba(${data[0]},${data[1]},${data[2]},${data[3] / 255})`
  }
  if (topH > 0) {
    ctx.drawImage(rendered, 0, 0, oldW, 1, leftW, 0, oldW, topH)
    ctx.fillStyle = edgeColor(0, 0)
    ctx.fillRect(0, 0, leftW, topH)
    ctx.fillStyle = edgeColor(oldW - 1, 0)
    ctx.fillRect(leftW + oldW, 0, rightW, topH)
  }
  if (bottomH > 0) {
    ctx.drawImage(rendered, 0, oldH - 1, oldW, 1, leftW, topH + oldH, oldW, bottomH)
    ctx.fillStyle = edgeColor(0, oldH - 1)
    ctx.fillRect(0, topH + oldH, leftW, bottomH)
    ctx.fillStyle = edgeColor(oldW - 1, oldH - 1)
    ctx.fillRect(leftW + oldW, topH + oldH, rightW, bottomH)
  }
  if (leftW > 0) ctx.drawImage(rendered, 0, 0, 1, oldH, 0, topH, leftW, oldH)
  if (rightW > 0) ctx.drawImage(rendered, oldW - 1, 0, 1, oldH, leftW + oldW, topH, rightW, oldH)

  const mask = document.createElement('canvas')
  mask.width = width
  mask.height = height
  const maskCtx = mask.getContext('2d')
  if (!maskCtx) return null
  maskCtx.fillStyle = '#000'
  maskCtx.fillRect(0, 0, width, height)
  maskCtx.fillStyle = '#fff'
  const overlap = tile
  if (topH > 0) maskCtx.fillRect(0, 0, width, topH + overlap)
  if (bottomH > 0) maskCtx.fillRect(0, height - bottomH - overlap, width, bottomH + overlap)
  if (leftW > 0) maskCtx.fillRect(0, 0, leftW + overlap, height)
  if (rightW > 0) maskCtx.fillRect(width - rightW - overlap, 0, rightW + overlap, height)
  return {
    base: canvas.toDataURL('image/png'),
    mask: mask.toDataURL('image/png'),
    width,
    height,
  }
}
