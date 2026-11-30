/**
 * 像素编辑器的背景去除。它作用于用户正在查看的缓冲，
 * 因此可以像其他工具一样撤销，
 * 吸管也能直接从画布上取色。
 */
import type { PixelImage } from './pixels'

export interface MatteColor {
  r: number
  g: number
  b: number
}

export interface MatteOptions {
  colors: MatteColor[]
  /** 各通道差值之和，仍算同一颜色的阈值。 */
  tolerance: number
  /**
   * true：仅去除与画布边缘连通的背景（常规抠图）。
   * false：去除画面上该颜色的每个像素（会剥掉外框或网格线）。
   */
  contiguous: boolean
}

/** 把 `#rrggbb` 解析为底色；字符串不可用时返回 null。 */
export function parseMatteColor(hex: string): MatteColor | null {
  const value = hex.replace('#', '')
  if (value.length !== 6) return null
  const r = parseInt(value.slice(0, 2), 16)
  const g = parseInt(value.slice(2, 4), 16)
  const b = parseInt(value.slice(4, 6), 16)
  if (!Number.isFinite(r) || !Number.isFinite(g) || !Number.isFinite(b)) return null
  return { r, g, b }
}

function matches(r: number, g: number, b: number, a: number, options: MatteOptions): boolean {
  if (a === 0) return false
  for (const target of options.colors) {
    const distance = Math.abs(r - target.r) + Math.abs(g - target.g) + Math.abs(b - target.b)
    if (distance <= options.tolerance) return true
  }
  return false
}

/** 清除匹配的像素，并返回清除的数量。 */
export function keyColors(image: PixelImage, options: MatteOptions): number {
  if (options.colors.length === 0) return 0
  const { width, height } = image
  const data = image.data
  let cleared = 0

  if (!options.contiguous) {
    for (let at = 0; at < data.length; at += 4) {
      if (!matches(data[at], data[at + 1], data[at + 2], data[at + 3], options)) continue
      data[at] = 0
      data[at + 1] = 0
      data[at + 2] = 0
      data[at + 3] = 0
      cleared += 1
    }
    return cleared
  }

  const seen = new Uint8Array(width * height)
  const queue: number[] = []
  const push = (x: number, y: number) => {
    if (x < 0 || y < 0 || x >= width || y >= height) return
    const index = y * width + x
    if (seen[index]) return
    const at = index * 4
    if (!matches(data[at], data[at + 1], data[at + 2], data[at + 3], options)) return
    seen[index] = 1
    queue.push(index)
  }
  for (let x = 0; x < width; x += 1) {
    push(x, 0)
    push(x, height - 1)
  }
  for (let y = 0; y < height; y += 1) {
    push(0, y)
    push(width - 1, y)
  }
  for (let head = 0; head < queue.length; head += 1) {
    const index = queue[head]
    const x = index % width
    const y = (index - x) / width
    const at = index * 4
    data[at] = 0
    data[at + 1] = 0
    data[at + 2] = 0
    data[at + 3] = 0
    cleared += 1
    push(x - 1, y)
    push(x + 1, y)
    push(x, y - 1)
    push(x, y + 1)
  }
  return cleared
}

/**
 * 沿画布边缘对颜色做聚类。AI 图像通常带有轻微
 * 的噪声背景，因此会提供多个聚类，而不是一个精确颜色。
 */
export function borderPalette(image: PixelImage, max = 4): MatteColor[] {
  const { width, height } = image
  if (width < 2 || height < 2) return []
  const buckets = new Map<number, { count: number; r: number; g: number; b: number }>()
  const data = image.data
  const visit = (x: number, y: number) => {
    const at = (y * width + x) * 4
    if (data[at + 3] === 0) return
    const r = data[at]
    const g = data[at + 1]
    const b = data[at + 2]
    const key = ((r >> 4) << 8) | ((g >> 4) << 4) | (b >> 4)
    const entry = buckets.get(key) ?? { count: 0, r: 0, g: 0, b: 0 }
    entry.count += 1
    entry.r += r
    entry.g += g
    entry.b += b
    buckets.set(key, entry)
  }
  for (let x = 0; x < width; x += 1) {
    visit(x, 0)
    visit(x, height - 1)
  }
  for (let y = 0; y < height; y += 1) {
    visit(0, y)
    visit(width - 1, y)
  }
  return [...buckets.values()]
    .sort((a, b) => b.count - a.count)
    .slice(0, max)
    .map((entry) => ({
      r: Math.round(entry.r / entry.count),
      g: Math.round(entry.g / entry.count),
      b: Math.round(entry.b / entry.count),
    }))
}

export function matteHex(color: MatteColor): string {
  const part = (value: number) => Math.max(0, Math.min(255, Math.round(value))).toString(16).padStart(2, '0')
  return `#${part(color.r)}${part(color.g)}${part(color.b)}`
}
