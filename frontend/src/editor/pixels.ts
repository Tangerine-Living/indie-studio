/**
 * 纯栅格工具。每个函数都作用于扁平的 RGBA 缓冲，
 * 可以在没有画布的情况下做单元测试，并被编辑器、缩略图，
 * 以及后续的 Go 端后处理流程复用。
 */

export interface PixelImage {
  width: number
  height: number
  /** 直通 RGBA，每像素 4 字节，按行优先排列。 */
  data: Uint8ClampedArray
}

export interface RGBA {
  r: number
  g: number
  b: number
  a: number
}

export const TRANSPARENT: RGBA = { r: 0, g: 0, b: 0, a: 0 }

export function createImage(width: number, height: number): PixelImage {
  const w = Math.max(1, Math.floor(width))
  const h = Math.max(1, Math.floor(height))
  return { width: w, height: h, data: new Uint8ClampedArray(w * h * 4) }
}

export function cloneImage(image: PixelImage): PixelImage {
  return { width: image.width, height: image.height, data: new Uint8ClampedArray(image.data) }
}

export function inBounds(image: PixelImage, x: number, y: number): boolean {
  return x >= 0 && y >= 0 && x < image.width && y < image.height
}

export function pixelAt(image: PixelImage, x: number, y: number): RGBA {
  if (!inBounds(image, x, y)) return { ...TRANSPARENT }
  const at = (y * image.width + x) * 4
  return {
    r: image.data[at],
    g: image.data[at + 1],
    b: image.data[at + 2],
    a: image.data[at + 3],
  }
}

/** 覆写单个像素。越界的写入会被忽略。 */
export function setPixel(image: PixelImage, x: number, y: number, color: RGBA): void {
  if (!inBounds(image, x, y)) return
  const at = (y * image.width + x) * 4
  image.data[at] = color.r
  image.data[at + 1] = color.g
  image.data[at + 2] = color.b
  image.data[at + 3] = color.a
}

/** 单个像素的源覆盖混合，用于半透明画笔。 */
export function blendPixel(image: PixelImage, x: number, y: number, color: RGBA): void {
  if (!inBounds(image, x, y) || color.a === 0) return
  if (color.a === 255) {
    setPixel(image, x, y, color)
    return
  }
  const at = (y * image.width + x) * 4
  const srcA = color.a / 255
  const dstA = image.data[at + 3] / 255
  const outA = srcA + dstA * (1 - srcA)
  if (outA === 0) return
  image.data[at] = Math.round((color.r * srcA + image.data[at] * dstA * (1 - srcA)) / outA)
  image.data[at + 1] = Math.round((color.g * srcA + image.data[at + 1] * dstA * (1 - srcA)) / outA)
  image.data[at + 2] = Math.round((color.b * srcA + image.data[at + 2] * dstA * (1 - srcA)) / outA)
  image.data[at + 3] = Math.round(outA * 255)
}

/**
 * 将一份 RGBA 缓冲原地合成到另一份上。`opacity` 缩放
 * 源的 alpha，完全不透明的像素直接复制而不做混合，
 * 使常见的“不透明图层叠在背景上”这一情形保持廉价。
 */
export function blendOver(dst: Uint8ClampedArray, src: Uint8ClampedArray, opacity = 1): void {
  if (opacity <= 0) return
  const plain = opacity >= 1
  for (let at = 0; at < dst.length; at += 4) {
    const rawA = src[at + 3]
    if (rawA === 0) continue
    if (plain && rawA === 255) {
      dst[at] = src[at]
      dst[at + 1] = src[at + 1]
      dst[at + 2] = src[at + 2]
      dst[at + 3] = 255
      continue
    }
    const sa = (rawA / 255) * opacity
    const da = dst[at + 3] / 255
    const outA = sa + da * (1 - sa)
    if (outA <= 0) continue
    const keep = da * (1 - sa)
    dst[at] = Math.round((src[at] * sa + dst[at] * keep) / outA)
    dst[at + 1] = Math.round((src[at + 1] * sa + dst[at + 1] * keep) / outA)
    dst[at + 2] = Math.round((src[at + 2] * sa + dst[at + 2] * keep) / outA)
    dst[at + 3] = Math.round(outA * 255)
  }
}

/**
 * 以 (x, y) 为中心的方形画笔。尺寸为 1 时是单个像素；尺寸为 2 时覆盖
 * (x, y) 及其右下方的像素，与常见像素编辑器一致。可选的
 * 遮罩（同尺寸的选区）会裁剪落笔。
 */
export function stamp(
  image: PixelImage,
  x: number,
  y: number,
  size: number,
  color: RGBA,
  mask?: Uint8Array | null,
): void {
  const s = Math.max(1, Math.floor(size))
  const offset = Math.floor((s - 1) / 2)
  const endX = x - offset + s - 1
  const endY = y - offset + s - 1
  for (let py = y - offset; py <= endY; py += 1) {
    for (let px = x - offset; px <= endX; px += 1) {
      if (mask && (!inBounds(image, px, py) || !mask[py * image.width + px])) continue
      // 完全透明的画笔会擦除而不是混合。
      if (color.a === 0) setPixel(image, px, py, color)
      else blendPixel(image, px, py, color)
    }
  }
}

export interface Brush {
  size: number
  color: RGBA
  /** 可选的选区遮罩；绘制被裁剪到所选像素内。 */
  mask?: Uint8Array | null
}

/** Bresenham 直线穿过的像素，包含端点。 */
export function linePoints(
  x0: number,
  y0: number,
  x1: number,
  y1: number,
): Array<{ x: number; y: number }> {
  let x = Math.round(x0)
  let y = Math.round(y0)
  const tx = Math.round(x1)
  const ty = Math.round(y1)
  const dx = Math.abs(tx - x)
  const dy = Math.abs(ty - y)
  const sx = x < tx ? 1 : -1
  const sy = y < ty ? 1 : -1
  let err = dx - dy
  const points: Array<{ x: number; y: number }> = []
  for (;;) {
    points.push({ x, y })
    if (x === tx && y === ty) break
    const e2 = err * 2
    if (e2 > -dy) {
      err -= dy
      x += sx
    }
    if (e2 < dx) {
      err += dx
      y += sy
    }
  }
  return points
}

export function drawLine(
  image: PixelImage,
  x0: number,
  y0: number,
  x1: number,
  y1: number,
  brush: Brush,
): void {
  let x = Math.round(x0)
  let y = Math.round(y0)
  const tx = Math.round(x1)
  const ty = Math.round(y1)
  const dx = Math.abs(tx - x)
  const dy = Math.abs(ty - y)
  const sx = x < tx ? 1 : -1
  const sy = y < ty ? 1 : -1
  let err = dx - dy
  for (;;) {
    stamp(image, x, y, brush.size, brush.color, brush.mask)
    if (x === tx && y === ty) break
    const e2 = err * 2
    if (e2 > -dy) {
      err -= dy
      x += sx
    }
    if (e2 < dx) {
      err += dx
      y += sy
    }
  }
}

export function drawRect(
  image: PixelImage,
  x0: number,
  y0: number,
  x1: number,
  y1: number,
  brush: Brush,
  filled = false,
): void {
  const left = Math.min(x0, x1)
  const right = Math.max(x0, x1)
  const top = Math.min(y0, y1)
  const bottom = Math.max(y0, y1)
  if (filled) {
    for (let y = top; y <= bottom; y += 1) {
      drawLine(image, left, y, right, y, brush)
    }
    return
  }
  drawLine(image, left, top, right, top, brush)
  drawLine(image, right, top, right, bottom, brush)
  drawLine(image, right, bottom, left, bottom, brush)
  drawLine(image, left, bottom, left, top, brush)
}

export function drawEllipse(
  image: PixelImage,
  x0: number,
  y0: number,
  x1: number,
  y1: number,
  brush: Brush,
  filled = false,
): void {
  const left = Math.min(x0, x1)
  const right = Math.max(x0, x1)
  const top = Math.min(y0, y1)
  const bottom = Math.max(y0, y1)
  const rx = (right - left) / 2
  const ry = (bottom - top) / 2
  const cx = (left + right) / 2
  const cy = (top + bottom) / 2
  if (rx < 0.5 || ry < 0.5) {
    drawLine(image, left, top, right, bottom, brush)
    return
  }
  for (let y = top; y <= bottom; y += 1) {
    const dy = (y - cy) / (ry + 0.5)
    const span = Math.sqrt(Math.max(0, 1 - dy * dy)) * (rx + 0.5)
    // 像素中心位于 +0.5，因此该行从中心落在椭圆内的首个像素
    // 一直延伸到最后一个像素，并裁剪到图像边界。
    const start = Math.max(0, Math.ceil(cx - span - 0.5))
    const end = Math.min(image.width - 1, Math.floor(cx + span - 0.5))
    if (filled) {
      drawLine(image, start, y, end, y, brush)
      continue
    }
    // 描边：绘制每一行外侧的 1px，以及行两端的像素。
    stamp(image, start, y, brush.size, brush.color, brush.mask)
    stamp(image, end, y, brush.size, brush.color, brush.mask)
    const above = Math.abs(y - 1 - cy) / (ry + 0.5)
    const below = Math.abs(y + 1 - cy) / (ry + 0.5)
    if (above > 1 || below > 1 || Math.abs(dy) > 0.92) {
      drawLine(image, start, y, end, y, brush)
    }
  }
}

export interface FillOptions {
  /** 选区遮罩；遮罩之外的像素保持不动。 */
  mask?: Uint8Array | null
  /** false 会填充图像中所有匹配的像素，无论是否连通。 */
  contiguous?: boolean
}

/**
 * 带逐通道容差的泛洪填充。`tolerance` 取 0..255，应用于
 * 每个通道的差值。连通填充采用四连通。
 */
export function floodFill(
  image: PixelImage,
  x: number,
  y: number,
  color: RGBA,
  tolerance = 0,
  options: FillOptions = {},
): number {
  const sx = Math.floor(x)
  const sy = Math.floor(y)
  if (!inBounds(image, sx, sy)) return 0
  const mask = options.mask ?? null
  if (mask && !mask[sy * image.width + sx]) return 0
  const target = pixelAt(image, sx, sy)
  if (matches(target, color, 0)) return 0
  const tol = Math.max(0, Math.min(255, tolerance))
  let filled = 0
  if (options.contiguous === false) {
    for (let py = 0; py < image.height; py += 1) {
      for (let px = 0; px < image.width; px += 1) {
        const index = py * image.width + px
        if (mask && !mask[index]) continue
        if (!matches(pixelAt(image, px, py), target, tol)) continue
        setPixel(image, px, py, color)
        filled += 1
      }
    }
    return filled
  }
  const visited = new Uint8Array(image.width * image.height)
  const stack: number[] = [sx, sy]
  while (stack.length > 0) {
    const py = stack.pop() as number
    const px = stack.pop() as number
    if (px < 0 || py < 0 || px >= image.width || py >= image.height) continue
    const index = py * image.width + px
    if (visited[index]) continue
    visited[index] = 1
    if (mask && !mask[index]) continue
    if (!matches(pixelAt(image, px, py), target, tol)) continue
    setPixel(image, px, py, color)
    filled += 1
    stack.push(px + 1, py, px - 1, py, px, py + 1, px, py - 1)
  }
  return filled
}

/** 填充、魔棒与色板换色共用的逐通道颜色比较。 */
export function colorMatches(a: RGBA, b: RGBA, tolerance: number): boolean {
  return (
    Math.abs(a.r - b.r) <= tolerance &&
    Math.abs(a.g - b.g) <= tolerance &&
    Math.abs(a.b - b.b) <= tolerance &&
    Math.abs(a.a - b.a) <= tolerance
  )
}

function matches(a: RGBA, b: RGBA, tolerance: number): boolean {
  return colorMatches(a, b, tolerance)
}

/* ------------------------------------------------------------------ 颜色 */

const HEX = /^#?([0-9a-f]{3,8})$/i

export function hexToRGBA(hex: string): RGBA | null {
  const match = HEX.exec(hex.trim())
  if (!match) return null
  let value = match[1]
  if (value.length === 3) {
    value = value
      .split('')
      .map((char) => char + char)
      .join('')
  }
  if (value.length === 6) value += 'ff'
  if (value.length !== 8) return null
  return {
    r: parseInt(value.slice(0, 2), 16),
    g: parseInt(value.slice(2, 4), 16),
    b: parseInt(value.slice(4, 6), 16),
    a: parseInt(value.slice(6, 8), 16),
  }
}

export function rgbaToHex(color: RGBA): string {
  const part = (n: number) => Math.round(Math.max(0, Math.min(255, n))).toString(16).padStart(2, '0')
  const base = `#${part(color.r)}${part(color.g)}${part(color.b)}`
  return color.a >= 255 ? base : `${base}${part(color.a)}`
}

/** 最近邻整数放大，用于预览与缩略图。 */
