/**
 * 像素完美的手绘笔触。用 1px 画笔绘制的普通 Bresenham 直线
 * 会在浅对角线上产生重影的拐角；这个累加器会去掉
 * 当三个连续绘制的像素构成 L 形时的拐角像素。因为笔触可能
 * 会再次经过同一个像素，原色按像素逐个跟踪，
 * 且只在最后一个引用消失时才恢复。
 */
import { inBounds, linePoints, type PixelImage, type RGBA } from './pixels'

export interface StrokePoint {
  x: number
  y: number
}

function orthoAdjacent(a: StrokePoint, b: StrokePoint): boolean {
  return Math.abs(a.x - b.x) + Math.abs(a.y - b.y) === 1
}

function diagonalAdjacent(a: StrokePoint, b: StrokePoint): boolean {
  return Math.abs(a.x - b.x) === 1 && Math.abs(a.y - b.y) === 1
}

export class PixelPerfectStroke {
  private readonly image: PixelImage
  private readonly color: RGBA
  private readonly mask: Uint8Array | null
  private points: StrokePoint[] = []
  private counts = new Map<number, number>()
  private originals = new Map<number, RGBA>()
  private last: StrokePoint | null = null

  constructor(image: PixelImage, color: RGBA, mask?: Uint8Array | null) {
    this.image = image
    this.color = color
    this.mask = mask ?? null
  }

  /** 绘制第一个像素并锚定笔触。 */
  start(x: number, y: number): void {
    this.last = { x, y }
    this.addPoint(x, y)
  }

  /** 把笔触经过每个中间像素延伸到 (x, y)。 */
  moveTo(x: number, y: number): void {
    if (!this.last) {
      this.start(x, y)
      return
    }
    const points = linePoints(this.last.x, this.last.y, x, y)
    for (let index = 1; index < points.length; index += 1) {
      this.addPoint(points[index].x, points[index].y)
    }
    this.last = { x, y }
  }

  private addPoint(x: number, y: number): void {
    if (!inBounds(this.image, x, y)) return
    if (this.mask && !this.mask[y * this.image.width + x]) return
    this.paint(x, y)
    this.points.push({ x, y })
    this.fixCorners()
  }

  private paint(x: number, y: number): void {
    const index = y * this.image.width + x
    const at = index * 4
    const data = this.image.data
    if (!this.counts.has(index)) {
      this.originals.set(index, {
        r: data[at],
        g: data[at + 1],
        b: data[at + 2],
        a: data[at + 3],
      })
      this.counts.set(index, 0)
    }
    this.counts.set(index, (this.counts.get(index) ?? 0) + 1)
    data[at] = this.color.r
    data[at + 1] = this.color.g
    data[at + 2] = this.color.b
    data[at + 3] = this.color.a
  }

  private unpaint(x: number, y: number): void {
    const index = y * this.image.width + x
    const count = this.counts.get(index) ?? 0
    if (count > 1) {
      this.counts.set(index, count - 1)
      return
    }
    this.counts.delete(index)
    const original = this.originals.get(index)
    const at = index * 4
    const data = this.image.data
    if (original) {
      data[at] = original.r
      data[at + 1] = original.g
      data[at + 2] = original.b
      data[at + 3] = original.a
    } else {
      data[at] = 0
      data[at + 1] = 0
      data[at + 2] = 0
      data[at + 3] = 0
    }
  }

  /** 去掉 L 形三连中的中间像素，必要时重复执行。 */
  private fixCorners(): void {
    while (this.points.length >= 3) {
      const n = this.points.length
      const a = this.points[n - 3]
      const b = this.points[n - 2]
      const c = this.points[n - 1]
      if (!orthoAdjacent(a, b) || !orthoAdjacent(b, c) || !diagonalAdjacent(a, c)) break
      this.points.splice(n - 2, 1)
      this.unpaint(b.x, b.y)
    }
  }
}

/** 供测试与未来预览使用的纯路径过滤器。 */
export function pixelPerfectPath(points: ReadonlyArray<StrokePoint>): StrokePoint[] {
  const out: StrokePoint[] = []
  for (const point of points) {
    out.push(point)
    while (out.length >= 3) {
      const n = out.length
      const a = out[n - 3]
      const b = out[n - 2]
      const c = out[n - 1]
      if (!orthoAdjacent(a, b) || !orthoAdjacent(b, c) || !diagonalAdjacent(a, c)) break
      out.splice(n - 2, 1)
    }
  }
  return out
}
