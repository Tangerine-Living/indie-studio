/**
 * 像素编辑器的画布管线：上传像素缓冲、渲染循环使用的缓存画布、
 * 按图像缓存的画布、洋葱皮着色，以及文档后方与上方的两种
 * 装饰。这部分逻辑从页面中抽出，
 * 让渲染路径读起来就是“布局 + 合成调用”。
 */
import type { PixelImage } from './pixels'

/** 每次像素修改都会递增；缓存画布在它变化时重新上传。 */
let canvasRev = 0

export function invalidateCanvases(): void {
  canvasRev += 1
}

/** PixelImage 到画布的转换，不做缓存；结果由调用方持有。 */
export function imageCanvas(image: PixelImage): HTMLCanvasElement | null {
  const canvas = document.createElement('canvas')
  canvas.width = image.width
  canvas.height = image.height
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  const frame = ctx.createImageData(image.width, image.height)
  frame.data.set(image.data)
  ctx.putImageData(frame, 0, 0)
  return canvas
}

const imageCanvases = new WeakMap<PixelImage, { canvas: HTMLCanvasElement; rev: number }>()

/** PixelImage 到画布的转换，仅在像素修改使版本号递增时才重新上传。 */
export function cachedImageCanvas(image: PixelImage): HTMLCanvasElement {
  let entry = imageCanvases.get(image)
  if (!entry) {
    entry = { canvas: document.createElement('canvas'), rev: -1 }
    imageCanvases.set(image, entry)
  }
  const canvas = entry.canvas
  if (canvas.width !== image.width || canvas.height !== image.height) {
    canvas.width = image.width
    canvas.height = image.height
    entry.rev = -1
  }
  if (entry.rev !== canvasRev) {
    const ctx = canvas.getContext('2d')
    if (ctx) {
      const frame = ctx.createImageData(image.width, image.height)
      frame.data.set(image.data)
      ctx.putImageData(frame, 0, 0)
      entry.rev = canvasRev
    }
  }
  return canvas
}

const tintCanvases = new WeakMap<
  PixelImage,
  { canvas: HTMLCanvasElement; rev: number; tint: string }
>()

/** 洋葱皮着色，按图像与着色各缓存一张画布。 */
export function tintedCanvas(image: PixelImage, tint: string): HTMLCanvasElement {
  let entry = tintCanvases.get(image)
  if (!entry) {
    entry = { canvas: document.createElement('canvas'), rev: -1, tint: '' }
    tintCanvases.set(image, entry)
  }
  const canvas = entry.canvas
  if (canvas.width !== image.width || canvas.height !== image.height) {
    canvas.width = image.width
    canvas.height = image.height
    entry.rev = -1
  }
  if (entry.rev !== canvasRev || entry.tint !== tint) {
    const ctx = canvas.getContext('2d')
    if (!ctx) return cachedImageCanvas(image)
    const frame = ctx.createImageData(image.width, image.height)
    frame.data.set(image.data)
    ctx.putImageData(frame, 0, 0)
    ctx.globalCompositeOperation = 'source-atop'
    ctx.fillStyle = tint
    ctx.fillRect(0, 0, image.width, image.height)
    ctx.globalCompositeOperation = 'source-over'
    entry.rev = canvasRev
    entry.tint = tint
  }
  return canvas
}

/**
 * 绘制一次合成，并裁剪到屏幕可见的像素区域。裁剪使
 * GPU 工作量与视口成正比，而不是与文档尺寸成正比。
 */
export function paintComposite(
  ctx: CanvasRenderingContext2D,
  composite: PixelImage,
  origin: { x: number; y: number },
  z: number,
  alpha: number,
  tint: string | null,
  region: { x: number; y: number; w: number; h: number },
): void {
  if (region.w <= 0 || region.h <= 0) return
  const source = tint ? tintedCanvas(composite, tint) : cachedImageCanvas(composite)
  ctx.save()
  ctx.globalAlpha = alpha
  ctx.imageSmoothingEnabled = false
  ctx.drawImage(
    source,
    region.x,
    region.y,
    region.w,
    region.h,
    origin.x + region.x * z,
    origin.y + region.y * z,
    region.w * z,
    region.h * z,
  )
  ctx.restore()
}

let backingPattern: CanvasPattern | null = null

/**
 * 透明像素的画布底纹：浅色棋盘格，这是像素为空而非已绘制的常见
 * 标志。该图案锚定在屏幕上，
 * 因此平移文档不会把它一起拖动。
 */
export function drawCanvasBacking(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
): void {
  if (!backingPattern) {
    const tile = document.createElement('canvas')
    tile.width = 16
    tile.height = 16
    const paint = tile.getContext('2d')
    if (paint) {
      paint.fillStyle = '#f7f9fb'
      paint.fillRect(0, 0, 16, 16)
      paint.fillStyle = '#e3e8ee'
      paint.fillRect(0, 0, 8, 8)
      paint.fillRect(8, 8, 8, 8)
      backingPattern = ctx.createPattern(tile, 'repeat')
    }
  }
  ctx.fillStyle = backingPattern ?? '#f7f9fb'
  ctx.fillRect(x, y, w, h)
}

/** 覆盖文档可见部分的 1 像素网格。 */
export function drawPixelGrid(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  z: number,
  cw: number,
  ch: number,
): void {
  ctx.strokeStyle = 'rgba(255,255,255,0.07)'
  ctx.lineWidth = 1
  ctx.beginPath()
  const firstX = Math.max(1, Math.ceil((Math.max(x, 0) - x) / z))
  const lastX = Math.floor((Math.min(x + w, cw) - x) / z)
  for (let col = firstX; col <= lastX; col += 1) {
    const px = x + col * z
    ctx.moveTo(px + 0.5, Math.max(y, 0))
    ctx.lineTo(px + 0.5, Math.min(y + h, ch))
  }
  const firstY = Math.max(1, Math.ceil((Math.max(y, 0) - y) / z))
  const lastY = Math.floor((Math.min(y + h, ch) - y) / z)
  for (let row = firstY; row <= lastY; row += 1) {
    const py = y + row * z
    ctx.moveTo(Math.max(x, 0), py + 0.5)
    ctx.lineTo(Math.min(x + w, cw), py + 0.5)
  }
  ctx.stroke()
}

/** 当前选区路径的黑白蚂蚁线。 */
export function dashedStroke(ctx: CanvasRenderingContext2D): void {
  ctx.lineWidth = 1
  ctx.setLineDash([4, 4])
  ctx.lineDashOffset = 0
  ctx.strokeStyle = 'rgba(0,0,0,0.85)'
  ctx.stroke()
  ctx.lineDashOffset = 4
  ctx.strokeStyle = 'rgba(255,255,255,0.95)'
  ctx.stroke()
  ctx.setLineDash([])
}
