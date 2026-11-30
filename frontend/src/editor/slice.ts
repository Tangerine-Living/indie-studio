/**
 * 在编辑器自身像素中完成的图集切片：切片是一种编辑，
 * 因此必须可撤销，且只在用户保存版本时才落盘，
 * 这里的一切都不触及项目存储。
 */
import { createImage, pixelAt } from './pixels'
import type { PixelImage } from './pixels'

/** 图集中的一个单元格，以源图像像素为单位。 */
export interface SliceCell {
  x: number
  y: number
  w: number
  h: number
}

/** 均分图集的单元格，在检测不到网格时使用。 */
export function evenCells(
  width: number,
  height: number,
  columns: number,
  rows: number,
  margin: number,
  gutter: number,
): SliceCell[] {
  const availableW = width - 2 * margin - (columns - 1) * gutter
  const availableH = height - 2 * margin - (rows - 1) * gutter
  if (availableW < 1 || availableH < 1 || columns < 1 || rows < 1) return []
  const cells: SliceCell[] = []
  for (let row = 0; row < rows; row += 1) {
    for (let column = 0; column < columns; column += 1) {
      const x0 = margin + Math.floor((column * availableW) / columns) + column * gutter
      const x1 = margin + Math.floor(((column + 1) * availableW) / columns) + column * gutter
      const y0 = margin + Math.floor((row * availableH) / rows) + row * gutter
      const y1 = margin + Math.floor(((row + 1) * availableH) / rows) + row * gutter
      cells.push({ x: x0, y: y0, w: x1 - x0, h: y1 - y0 })
    }
  }
  return cells
}

/**
 * 去掉单元格两侧近乎空的行。检测到的包围盒是不规则的——
 * 有些单元格在其艺术像素之前会多出几个透明像素——
 * 因此外框内缩必须从第一条真正的行开始计算。
 */
function trimClearEdges(source: PixelImage, cell: SliceCell): SliceCell {
  const cap = 16
  const clearShare = 0.1
  const data = source.data
  const stride = source.width
  const alphaAt = (x: number, y: number) => data[(y * stride + x) * 4 + 3]
  const columnClear = (x: number, y0: number, y1: number) => {
    let clear = 0
    for (let y = y0; y < y1; y += 1) if (alphaAt(x, y) < 8) clear += 1
    return clear >= (y1 - y0) * clearShare
  }
  const rowClear = (y: number, x0: number, x1: number) => {
    let clear = 0
    for (let x = x0; x < x1; x += 1) if (alphaAt(x, y) < 8) clear += 1
    return clear >= (x1 - x0) * clearShare
  }
  let { x, y, w, h } = cell
  for (let step = 0; step < cap && w > 2 && columnClear(x, y, y + h); step += 1) {
    x += 1
    w -= 1
  }
  for (let step = 0; step < cap && w > 2 && columnClear(x + w - 1, y, y + h); step += 1) {
    w -= 1
  }
  for (let step = 0; step < cap && h > 2 && rowClear(y, x, x + w); step += 1) {
    y += 1
    h -= 1
  }
  for (let step = 0; step < cap && h > 2 && rowClear(y + h - 1, x, x + w); step += 1) {
    h -= 1
  }
  return { x, y, w, h }
}

/**
 * 把单元格切成 `size` 大小的方形外框。方形取自单元格
 * 的中心，使 142×144 的单元格不被拉伸，随后用最近邻缩放，
 * 让像素保持锐利。
 */
export function cutCell(source: PixelImage, original: SliceCell, inset: number, size: number): PixelImage {
  const cell = trimClearEdges(source, original)
  const innerW = cell.w - inset * 2
  const innerH = cell.h - inset * 2
  const side = Math.max(1, Math.min(innerW, innerH))
  const x0 = cell.x + inset + Math.floor((innerW - side) / 2)
  const y0 = cell.y + inset + Math.floor((innerH - side) / 2)
  const out = createImage(size, size)
  const dst = out.data
  const src = source.data
  const stride = source.width
  for (let y = 0; y < size; y += 1) {
    const sy = y0 + Math.floor((y * side) / size)
    const row = sy * stride
    let at = y * size * 4
    for (let x = 0; x < size; x += 1) {
      const sx = x0 + Math.floor((x * side) / size)
      if (sy >= 0 && sy < source.height && sx >= 0 && sx < stride) {
        const from = (row + sx) * 4
        dst[at] = src[from]
        dst[at + 1] = src[from + 1]
        dst[at + 2] = src[from + 2]
        dst[at + 3] = src[from + 3]
      }
      at += 4
    }
  }
  return out
}

/** 把等尺寸的帧打包成一个图集，从左到右、从上到下。 */
export function packAtlas(frames: PixelImage[], columns: number, size: number): PixelImage {
  const rows = Math.max(1, Math.ceil(frames.length / Math.max(1, columns)))
  const atlas = createImage(columns * size, rows * size)
  const stride = atlas.width * 4
  frames.forEach((frame, index) => {
    const dx = (index % columns) * size
    const dy = Math.floor(index / columns) * size
    const copyRows = Math.min(frame.height, size, atlas.height - dy)
    const copyBytes = Math.min(frame.width, size, atlas.width - dx) * 4
    if (copyRows <= 0 || copyBytes <= 0) return
    const sourceStride = frame.width * 4
    for (let y = 0; y < copyRows; y += 1) {
      const from = y * sourceStride
      atlas.data.set(frame.data.subarray(from, from + copyBytes), (dy + y) * stride + dx * 4)
    }
  })
  return atlas
}
/** 切片对话框返回的内容：要写入文档的像素。 */
export interface SliceResult {
  kind: 'sheet' | 'tileset'
  frames: PixelImage[]
  columns: number
  rows: number
  fps: number
}

/** 切片对话框的布局检测结果。 */
export interface SliceGrid {
  columns: number
  rows: number
  margin: number
  gutter: number
  cellWidth: number
  cellHeight: number
  inset: number
  cells: SliceCell[]
}

type BackgroundTest = (r: number, g: number, b: number, a: number) => boolean

function backgroundTest(source: PixelImage): BackgroundTest {
  const { width, height } = source
  let clear = 0
  let border = 0
  for (let x = 0; x < width; x += 1) {
    for (const y of [0, height - 1]) {
      border += 1
      if (pixelAt(source, x, y).a < 128) clear += 1
    }
  }
  for (let y = 0; y < height; y += 1) {
    for (const x of [0, width - 1]) {
      border += 1
      if (pixelAt(source, x, y).a < 128) clear += 1
    }
  }
  if (border > 0 && clear * 2 >= border) {
    return (_r, _g, _b, alpha) => alpha < 128
  }
  // 已展平的图集：边框颜色（少数几个聚类）即背景。
  const buckets = new Map<number, { n: number; r: number; g: number; b: number }>()
  const visit = (x: number, y: number) => {
    const pixel = pixelAt(source, x, y)
    if (pixel.a < 128) return
    const key = ((pixel.r >> 4) << 8) | ((pixel.g >> 4) << 4) | (pixel.b >> 4)
    const entry = buckets.get(key) ?? { n: 0, r: 0, g: 0, b: 0 }
    entry.n += 1
    entry.r += pixel.r
    entry.g += pixel.g
    entry.b += pixel.b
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
  const targets = [...buckets.values()]
    .sort((a, b) => b.n - a.n)
    .slice(0, 4)
    .map((entry) => ({
      r: Math.round(entry.r / entry.n),
      g: Math.round(entry.g / entry.n),
      b: Math.round(entry.b / entry.n),
    }))
  if (targets.length === 0) return (_r, _g, _b, alpha) => alpha < 128
  return (r, g, b, alpha) => {
    if (alpha < 128) return true
    return targets.some(
      (target) => Math.abs(r - target.r) + Math.abs(g - target.g) + Math.abs(b - target.b) <= 24,
    )
  }
}

function contentSpans(fill: number[], axisLength: number): Array<[number, number]> {
  const limit = Math.max(1, Math.floor(axisLength / 200))
  const spans: Array<[number, number]> = []
  let start = -1
  fill.forEach((value, index) => {
    if (value > limit) {
      if (start < 0) start = index
      return
    }
    if (start >= 0) {
      spans.push([start, index - 1])
      start = -1
    }
  })
  if (start >= 0) spans.push([start, fill.length - 1])
  return spans
}

function median(values: number[]): number {
  if (values.length === 0) return 0
  const sorted = [...values].sort((a, b) => a - b)
  return sorted[Math.floor(sorted.length / 2)]
}

/** 单元格在向内 `radius` 像素处周边的红色通道均值。 */
function ringMean(source: PixelImage, cell: SliceCell, radius: number): [number, number, number] | null {
  const x0 = cell.x + radius
  const y0 = cell.y + radius
  const x1 = cell.x + cell.w - 1 - radius
  const y1 = cell.y + cell.h - 1 - radius
  if (x1 <= x0 || y1 <= y0) return null
  const data = source.data
  const stride = source.width
  let r = 0
  let g = 0
  let b = 0
  let n = 0
  const visit = (x: number, y: number) => {
    const at = (y * stride + x) * 4
    if (data[at + 3] === 0) return
    r += data[at]
    g += data[at + 1]
    b += data[at + 2]
    n += 1
  }
  for (let x = x0; x <= x1; x += 1) {
    visit(x, y0)
    visit(x, y1)
  }
  for (let y = y0 + 1; y < y1; y += 1) {
    visit(x0, y)
    visit(x1, y)
  }
  if (n === 0) return null
  return [r / n, g / n, b / n]
}

/**
 * 每个单元格带有多宽的外框。AI 图集在每个图块周围绘制相同的边框，
 * 因此外框环在草地与水面上看起来相同，而环内的内容不同——
 * 单元格出现分歧的第一个半径就是
 * 艺术开始的位置。
 */
function suggestInset(source: PixelImage, cells: SliceCell[]): number {
  if (cells.length < 2) return 0
  let limit = 8
  for (const cell of cells) limit = Math.min(limit, Math.floor(Math.min(cell.w, cell.h) / 3))
  if (limit < 1) return 0
  const variances: number[] = []
  for (let radius = 0; radius < limit; radius += 1) {
    const means: Array<[number, number, number]> = []
    for (const cell of cells) {
      const mean = ringMean(source, cell, radius)
      if (mean) means.push(mean)
    }
    if (means.length < 2) return 0
    const avg = means.reduce((acc, m) => [acc[0] + m[0], acc[1] + m[1], acc[2] + m[2]], [0, 0, 0])
    const centre = avg.map((value) => value / means.length)
    let sum = 0
    for (const mean of means) {
      const dr = mean[0] - centre[0]
      const dg = mean[1] - centre[1]
      const db = mean[2] - centre[2]
      sum += dr * dr + dg * dg + db * db
    }
    variances.push(sum / means.length)
  }
  let floor = variances[1] ?? 0
  for (let radius = 2; radius < variances.length; radius += 1) {
    const threshold = Math.max(3 * floor, 120)
    if (variances[radius] > threshold) return radius
    if (variances[radius] < floor) floor = variances[radius]
  }
  return 0
}

/**
 * 一幅完成的画面（绘制好的地图、海报）在每一行与每一列
 * 都有内容，且其边框不透明。背景规则因此会把整张
 * 图像报告为一个单元格，但这并不是图集网格。
 */
function isFullBleed(source: PixelImage): boolean {
  const { width, height } = source
  if (width < 64 || height < 64) return false
  let clear = 0
  let border = 0
  for (let x = 0; x < width; x += 1) {
    for (const y of [0, height - 1]) {
      border += 1
      if (pixelAt(source, x, y).a < 128) clear += 1
    }
  }
  for (let y = 0; y < height; y += 1) {
    for (const x of [0, width - 1]) {
      border += 1
      if (pixelAt(source, x, y).a < 128) clear += 1
    }
  }
  return border > 0 && clear * 2 < border
}

/**
 * 找出编辑器实际持有的图集的单元格——规则与
 * Go 端检测器相同，但作用于这些像素，因此检测与切割永远不会
 * 在“谈论的是哪张图像”上产生分歧。
 */
export function detectCells(source: PixelImage): SliceGrid | null {
  const { width, height } = source
  if (width < 4 || height < 4) return null
  const isBackground = backgroundTest(source)
  const colFill = new Array<number>(width).fill(0)
  const rowFill = new Array<number>(height).fill(0)
  const data = source.data
  for (let y = 0; y < height; y += 1) {
    const row = y * width
    for (let x = 0; x < width; x += 1) {
      const at = (row + x) * 4
      if (isBackground(data[at], data[at + 1], data[at + 2], data[at + 3])) continue
      colFill[x] += 1
      rowFill[y] += 1
    }
  }
  const colSpans = contentSpans(colFill, height)
  const rowSpans = contentSpans(rowFill, width)
  if (colSpans.length === 0 || rowSpans.length === 0) return null
  // 在一张满幅画面上只得到一格，意味着“未找到网格”，而不是“只有一帧”。
  if (colSpans.length === 1 && rowSpans.length === 1 && isFullBleed(source)) return null

  const cells: SliceCell[] = []
  for (const [y0, y1] of rowSpans) {
    for (const [x0, x1] of colSpans) {
      cells.push({ x: x0, y: y0, w: x1 - x0 + 1, h: y1 - y0 + 1 })
    }
  }
  const gaps: number[] = []
  for (let index = 1; index < colSpans.length; index += 1) {
    const gap = colSpans[index][0] - colSpans[index - 1][1] - 1
    if (gap > 0) gaps.push(gap)
  }
  return {
    columns: colSpans.length,
    rows: rowSpans.length,
    margin: Math.min(colSpans[0][0], rowSpans[0][0]),
    gutter: median(gaps),
    cellWidth: median(colSpans.map(([a, b]) => b - a + 1)),
    cellHeight: median(rowSpans.map(([a, b]) => b - a + 1)),
    inset: suggestInset(source, cells),
    cells,
  }
}
