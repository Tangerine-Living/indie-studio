/**
 * 图集几何。打包与布局都是纯函数，
 * 因此编辑器预览与 Go 端持久化共用同一个图集定义。
 */
import { createImage } from './pixels'
import type { PixelImage } from './pixels'

export interface SheetInfo {
  frameWidth: number
  frameHeight: number
  frameCount: number
  columns: number
  rows: number
  margin: number
  spacing: number
  fps: number
  loop: boolean
  /** 每帧的停留时间（毫秒）；省略表示按 `fps` 统一。 */
  durations?: number[]
  /** 写入动画元数据的切片名。 */
  tags?: string[]
}

function whole(value: number, fallback: number): number {
  return Number.isFinite(value) ? Math.floor(value) : fallback
}

/** 由 `count` 帧按 `columns` 列打包出的图集的像素尺寸。 */
export function sheetSize(
  frameWidth: number,
  frameHeight: number,
  count: number,
  columns: number,
  margin = 0,
  spacing = 0,
): { width: number; height: number; rows: number } {
  const width = Math.max(1, whole(frameWidth, 1))
  const height = Math.max(1, whole(frameHeight, 1))
  const total = Math.max(1, whole(count, 1))
  const cols = Math.max(1, Math.min(total, whole(columns, 1)))
  const rows = Math.ceil(total / cols)
  return {
    width: margin * 2 + cols * width + Math.max(0, cols - 1) * spacing,
    height: margin * 2 + rows * height + Math.max(0, rows - 1) * spacing,
    rows,
  }
}

/** 图集中某个单元格左上角的像素位置，按行优先。 */
export function frameOrigin(
  info: Pick<SheetInfo, 'frameWidth' | 'frameHeight' | 'columns' | 'margin' | 'spacing'>,
  index: number,
): { x: number; y: number } {
  const columns = Math.max(1, info.columns)
  const column = index % columns
  const row = Math.floor(index / columns)
  return {
    x: info.margin + column * (info.frameWidth + info.spacing),
    y: info.margin + row * (info.frameHeight + info.spacing),
  }
}

/** 按行优先把帧打包进图集；列表为空时返回 null。 */
export function composeSheet(
  frames: PixelImage[],
  columns: number,
  margin = 0,
  spacing = 0,
): PixelImage | null {
  if (frames.length === 0) return null
  const first = frames[0]
  const size = sheetSize(first.width, first.height, frames.length, columns, margin, spacing)
  const out = createImage(size.width, size.height)
  const info: SheetInfo = {
    frameWidth: first.width,
    frameHeight: first.height,
    frameCount: frames.length,
    columns: Math.max(1, Math.min(frames.length, whole(columns, 1))),
    rows: size.rows,
    margin,
    spacing,
    fps: 8,
    loop: true,
  }
  for (let index = 0; index < frames.length; index += 1) {
    const frame = frames[index]
    const origin = frameOrigin(info, index)
    const rows = Math.min(frame.height, out.height - origin.y)
    const bytes = Math.min(frame.width, out.width - origin.x) * 4
    if (rows <= 0 || bytes <= 0) continue
    // 每一帧的行在两个缓冲中都是连续的，因此每行只需一次 set()。
    const sourceStride = frame.width * 4
    for (let y = 0; y < rows; y += 1) {
      const from = y * sourceStride
      out.data.set(frame.data.subarray(from, from + bytes), ((origin.y + y) * out.width + origin.x) * 4)
    }
  }
  return out
}

/** 编辑器即将保存的版本所对应的图集元数据。 */
export function sheetInfoFor(
  frameWidth: number,
  frameHeight: number,
  count: number,
  columns: number,
  fps: number,
  loop: boolean,
  margin = 0,
  spacing = 0,
  durations?: number[],
  tags?: string[],
): SheetInfo {
  const size = sheetSize(frameWidth, frameHeight, count, columns, margin, spacing)
  return {
    frameWidth,
    frameHeight,
    frameCount: count,
    columns: Math.max(1, Math.min(count, whole(columns, 1))),
    rows: size.rows,
    margin,
    spacing,
    fps: Math.max(1, Math.min(60, whole(fps, 8) || 8)),
    loop,
    ...(durations && durations.length > 0 ? { durations: [...durations] } : {}),
    ...(tags && tags.length > 0 ? { tags: [...tags] } : {}),
  }
}
