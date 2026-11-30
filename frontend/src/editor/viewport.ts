/**
 * 编辑器视口：缩放档位、平移、画布尺寸，以及屏幕与像素的映射
 * 与边缘自动平移。纯视图状态，因此绘图流水线可以直接请求一个
 * 坐标点，而无需自己持有这些状态。
 */
import { reactive, ref } from 'vue'
import type { Ref } from 'vue'
import type { EditorDoc } from './document'

export const ZOOMS = [0.1, 0.25, 0.5, 1, 2, 3, 4, 6, 8, 12, 16, 24, 32]

const AUTO_PAN_EDGE = 28
const AUTO_PAN_STEP = 14

export interface ViewportDeps {
  getDoc: () => EditorDoc | null
  viewport: Ref<HTMLDivElement | null>
  surface: Ref<HTMLCanvasElement | null>
  /** 保存的打开偏好：适配窗口或显示 100%。 */
  openMode: () => string
  render: () => void
  scheduleRender: () => void
}

export function createViewport(deps: ViewportDeps) {
  const zoom = ref(4)
  const pan = reactive({ x: 0, y: 0 })
  /** fitZoom 需要已测量的视口；首次布局可能稍后才到。 */
  let fittedOnce = false

  function originFor(cw: number, ch: number, doc: EditorDoc, z: number) {
    return {
      x: Math.round((cw - doc.width * z) / 2 + pan.x),
      y: Math.round((ch - doc.height * z) / 2 + pan.y),
    }
  }

  function ensureCanvasSize(): { canvas: HTMLCanvasElement; cw: number; ch: number } | null {
    const canvas = deps.surface.value
    const box = deps.viewport.value
    if (!canvas || !box) return null
    const cw = box.clientWidth
    const ch = box.clientHeight
    if (cw <= 0 || ch <= 0) return null
    const ratio = Math.min(2, window.devicePixelRatio || 1)
    const width = Math.round(cw * ratio)
    const height = Math.round(ch * ratio)
    if (canvas.width !== width || canvas.height !== height) {
      canvas.width = width
      canvas.height = height
    }
    return { canvas, cw, ch }
  }

  /** 屏幕坐标 → 文档像素；可能有意落在画布之外。 */
  function pixelFromEvent(event: PointerEvent | WheelEvent): { x: number; y: number } | null {
    const doc = deps.getDoc()
    const box = deps.viewport.value
    if (!doc || !box) return null
    const rect = box.getBoundingClientRect()
    const z = zoom.value
    const origin = originFor(rect.width, rect.height, doc, z)
    const x = Math.floor((event.clientX - rect.left - origin.x) / z)
    const y = Math.floor((event.clientY - rect.top - origin.y) / z)
    return { x, y }
  }

  /**
   * 拖动进行中，当指针到达
   * 视口边缘时微调视图，使选区与笔触能延伸到可见区域之外
   * 而无需松开鼠标。
   */
  function autoPanDuringDrag(event: PointerEvent): void {
    const doc = deps.getDoc()
    const box = deps.viewport.value
    if (!doc || !box) return
    const rect = box.getBoundingClientRect()
    const scaledW = doc.width * zoom.value
    const scaledH = doc.height * zoom.value
    let dx = 0
    let dy = 0
    if (scaledW > rect.width) {
      if (event.clientX >= rect.right - AUTO_PAN_EDGE) dx = -AUTO_PAN_STEP
      else if (event.clientX <= rect.left + AUTO_PAN_EDGE) dx = AUTO_PAN_STEP
    }
    if (scaledH > rect.height) {
      if (event.clientY >= rect.bottom - AUTO_PAN_EDGE) dy = -AUTO_PAN_STEP
      else if (event.clientY <= rect.top + AUTO_PAN_EDGE) dy = AUTO_PAN_STEP
    }
    if (dx !== 0 || dy !== 0) {
      pan.x += dx
      pan.y += dy
      deps.scheduleRender()
    }
  }

  function nextZoom(direction: number): number {
    // 适配后的缩放可能落在两个档位之间，因此按数值比较，而非按索引。
    if (direction > 0) {
      return ZOOMS.find((level) => level > zoom.value + 1e-6) ?? ZOOMS[ZOOMS.length - 1]
    }
    return [...ZOOMS].reverse().find((level) => level < zoom.value - 1e-6) ?? ZOOMS[0]
  }

  function zoomIn(): void {
    zoom.value = nextZoom(1)
    deps.render()
  }

  function zoomOut(): void {
    zoom.value = nextZoom(-1)
    deps.render()
  }

  function onWheel(event: WheelEvent): void {
    zoom.value = zoom.value !== 0 && event.deltaY < 0 ? nextZoom(1) : nextZoom(-1)
    deps.scheduleRender()
  }

  function fitZoom(): void {
    const box = deps.viewport.value
    const doc = deps.getDoc()
    if (!box || !doc) return
    const cw = box.clientWidth
    const ch = box.clientHeight
    if (cw <= 0 || ch <= 0) return
    // 大图（AI 渲染）要适配就必须使用小数缩放；没有它
    // 它们会以 1× 打开，只显示中间透明的部分。
    const fit = Math.min((cw - 32) / doc.width, (ch - 32) / doc.height)
    if (fit < 1) {
      zoom.value = Math.max(0.05, Math.round(fit * 100) / 100)
    } else {
      let best = 1
      for (const level of ZOOMS) {
        if (doc.width * level <= cw - 32 && doc.height * level <= ch - 32) best = level
      }
      zoom.value = best
    }
    pan.x = 0
    pan.y = 0
    fittedOnce = true
    deps.render()
  }

  /** 应用保存的打开视图：适配窗口或显示 100%。 */
  function applyInitialView(): void {
    if (deps.openMode() === 'actual') {
      zoom.value = 1
      pan.x = 0
      pan.y = 0
      fittedOnce = true
      deps.render()
      return
    }
    fitZoom()
  }

  /**
   * 恢复上一次的缩放与平移。恢复后视图由用户决定，
   * 之后的布局变化不再自动重新适配。
   */
  function setView(nextZoom: number, nextPan: { x: number; y: number }): void {
    zoom.value = Math.max(0.05, nextZoom)
    pan.x = nextPan.x
    pan.y = nextPan.y
    fittedOnce = true
    deps.render()
  }

  /** 新文档需要在下一次布局时重新适配。 */
  function resetFit(): void {
    fittedOnce = false
  }

  function isFitted(): boolean {
    return fittedOnce
  }

  return {
    zoom,
    pan,
    originFor,
    ensureCanvasSize,
    pixelFromEvent,
    autoPanDuringDrag,
    nextZoom,
    zoomIn,
    zoomOut,
    onWheel,
    fitZoom,
    applyInitialView,
    setView,
    resetFit,
    isFitted,
  }
}
