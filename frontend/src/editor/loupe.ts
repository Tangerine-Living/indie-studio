/**
 * 取色时显示的放大镜：浏览器吸管把指针周围的
 * 像素放在 12 倍镜下，值得瞄准后再点一下。
 * 它自己持有 DOM 引用与绘制；页面只转发指针移动。
 */
import { nextTick, ref } from 'vue'
import type { Ref } from 'vue'
import { pixelAt } from './pixels'
import type { PixelImage } from './pixels'

export const LOUPE_PIXELS = 7
export const LOUPE_ZOOM = 12
export const LOUPE_SIZE = LOUPE_PIXELS * LOUPE_ZOOM

export interface LoupeState {
  left: number
  top: number
  hex: string
  px: number
  py: number
}

export interface LoupeDeps {
  /** 放大镜绘制所用的 <canvas> 模板引用。 */
  canvas: Ref<HTMLCanvasElement | null>
  docSize: () => { width: number; height: number } | null
  viewport: () => HTMLElement | null
  visible: () => boolean
  composite: () => PixelImage | null
  /** 把 RGBA 像素格式化为 `#rrggbb`。 */
  toHex: (pixel: { r: number; g: number; b: number; a: number }) => string
}

/** 按放大镜尺寸复用一份 ImageData，而不是每次移动都分配。 */
const lensImages = new Map<number, ImageData>()

function frameImageData(ctx: CanvasRenderingContext2D, width: number): ImageData {
  const existing = lensImages.get(width)
  if (existing) return existing
  const fresh = ctx.createImageData(width, width)
  lensImages.set(width, fresh)
  return fresh
}

export function createLoupe(deps: LoupeDeps) {
  const state = ref<LoupeState | null>(null)

  function clear(): void {
    state.value = null
  }

  function update(event: PointerEvent, point: { x: number; y: number } | null): void {
    const size = deps.docSize()
    const box = deps.viewport()
    if (!size || !box || !point || !deps.visible()) {
      clear()
      return
    }
    const rect = box.getBoundingClientRect()
    const offset = 18
    let left = event.clientX - rect.left + offset
    let top = event.clientY - rect.top + offset
    if (left + LOUPE_SIZE + 10 > rect.width) left = event.clientX - rect.left - LOUPE_SIZE - offset
    if (top + LOUPE_SIZE + 26 > rect.height) top = event.clientY - rect.top - LOUPE_SIZE - offset
    const inside = point.x >= 0 && point.y >= 0 && point.x < size.width && point.y < size.height
    const composite = deps.composite()
    const color = inside && composite ? pixelAt(composite, point.x, point.y) : { r: 0, g: 0, b: 0, a: 0 }
    state.value = {
      left,
      top,
      px: point.x,
      py: point.y,
      hex: deps.toHex(color).slice(0, 7),
    }
    void nextTick(draw)
  }

  /** 依据当前合成重绘放大镜；每次移动的开销都很低。 */
  function draw(): void {
    const target = deps.canvas.value
    const current = state.value
    const size = deps.docSize()
    const composite = deps.composite()
    if (!target || !current || !size || !composite) return
    target.width = LOUPE_SIZE
    target.height = LOUPE_SIZE
    const ctx = target.getContext('2d')
    if (!ctx) return
    const image = frameImageData(ctx, LOUPE_SIZE)
    const half = Math.floor(LOUPE_PIXELS / 2)
    for (let cy = 0; cy < LOUPE_PIXELS; cy += 1) {
      for (let cx = 0; cx < LOUPE_PIXELS; cx += 1) {
        const sx = current.px - half + cx
        const sy = current.py - half + cy
        const inDoc = sx >= 0 && sy >= 0 && sx < size.width && sy < size.height
        const pixel = inDoc ? pixelAt(composite, sx, sy) : { r: 0, g: 0, b: 0, a: 0 }
        const [r, g, b] = pixel.a === 0 ? [26, 33, 43] : [pixel.r, pixel.g, pixel.b]
        for (let dy = 0; dy < LOUPE_ZOOM; dy += 1) {
          for (let dx = 0; dx < LOUPE_ZOOM; dx += 1) {
            const at = ((cy * LOUPE_ZOOM + dy) * LOUPE_SIZE + cx * LOUPE_ZOOM + dx) * 4
            image.data[at] = r
            image.data[at + 1] = g
            image.data[at + 2] = b
            image.data[at + 3] = 255
          }
        }
      }
    }
    ctx.putImageData(image, 0, 0)
  }

  return { state, clear, update, draw }
}
