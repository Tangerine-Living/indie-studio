/**
 * 指针流水线：笔触、形状、油漆桶、吸管、选区、
 * 套索与移动工具，以及它们绘制的拖动预览。画笔尺寸、
 * 颜色与视图等一切查询都通过页面注入的 getter 完成，
 * 该模块只拥有交互状态。
 */
import { ref } from 'vue'
import { activeLayer, activeLayerImage } from './document'
import type { EditorDoc } from './document'
import { PixelPerfectStroke } from './stroke'
import type { Brush, PixelImage, RGBA } from './pixels'
import { cloneImage, createImage, drawEllipse, drawLine, drawRect, floodFill } from './pixels'
import {
  clearSelection,
  extractSelection,
  pasteImage,
  selectByColor,
  selectionFromPolygon,
  selectionFromRect,
  translateSelection,
  unionSelection,
} from './selection'
import type { Selection } from './selection'
import type { MirrorMode, ToolId } from './tools'
import { dashedStroke } from './canvas'

export interface PointerDeps {
  getDoc: () => EditorDoc | null
  getTool: () => ToolId
  getColor: () => RGBA
  /** 右键绘制使用的背景色。 */
  getSecondaryColor: () => RGBA
  getBrushSize: () => number
  getPixelPerfect: () => boolean
  getShapeFilled: () => boolean
  getFillTolerance: () => number
  getFillContiguous: () => boolean
  getSymmetry: () => MirrorMode
  getSelection: () => Selection | null
  setSelection: (value: Selection | null) => void
  isSpaceDown: () => boolean
  /** 取色处于待命状态时为 true；放大镜只在此时显示。 */
  isSampling: () => boolean
  isPlaying: () => boolean
  stopPlayback: () => void
  pickColor: (x: number, y: number, secondary: boolean) => void
  updateLoupe: (event: PointerEvent, point: { x: number; y: number } | null) => void
  clearLoupe: () => void
  setHover: (point: { x: number; y: number } | null) => void
  pixelFromEvent: (event: PointerEvent | WheelEvent) => { x: number; y: number } | null
  autoPanDuringDrag: (event: PointerEvent) => void
  panBy: (dx: number, dy: number) => void
  pushUndo: () => void
  invalidate: () => void
  markDirty: () => void
  render: () => void
  scheduleRender: () => void
}

interface DragRect {
  start: { x: number; y: number }
  current: { x: number; y: number }
  add: boolean
}

interface DragLasso {
  points: Array<{ x: number; y: number }>
  add: boolean
}

interface DragMove {
  base: PixelImage
  content: PixelImage
  origin: { x: number; y: number }
  mask: Selection | null
  start: { x: number; y: number }
}

export function createPointer(deps: PointerDeps) {
  const isPanning = ref(false)
  let panning: { x: number; y: number } | null = null
  /** 本次笔触是否由右键发起；是则用背景色绘制。 */
  let rightButton = false
  let stroke: {
    start: { x: number; y: number }
    last: { x: number; y: number }
    base: PixelImage | null
  } | null = null
  let pixelStrokes: PixelPerfectStroke[] = []
  let selectDrag: DragRect | null = null
  let lassoDrag: DragLasso | null = null
  let moveDrag: DragMove | null = null

  function mirroredPoints(x: number, y: number, doc: EditorDoc): Array<{ x: number; y: number }> {
    const mode = deps.getSymmetry()
    if (mode === 'none') return [{ x, y }]
    const points = [{ x, y }]
    const mx = doc.width - 1 - x
    const my = doc.height - 1 - y
    if (mode === 'x' || mode === 'xy') points.push({ x: mx, y })
    if (mode === 'y' || mode === 'xy') points.push({ x, y: my })
    if (mode === 'xy') points.push({ x: mx, y: my })
    return points
  }

  function paintShape(
    image: PixelImage,
    id: ToolId,
    from: { x: number; y: number },
    to: { x: number; y: number },
    brush: Brush,
  ): void {
    const filled = deps.getShapeFilled()
    if (id === 'line') {
      drawLine(image, from.x, from.y, to.x, to.y, brush)
    } else if (id === 'rect') {
      drawRect(image, from.x, from.y, to.x, to.y, brush, filled)
    } else if (id === 'ellipse') {
      drawEllipse(image, from.x, from.y, to.x, to.y, brush, filled)
    }
  }

  /** 当前笔触的颜色：橡皮透明；右键用背景色；其余用前景色。 */
  function paintColor(): RGBA {
    if (deps.getTool() === 'eraser') return { r: 0, g: 0, b: 0, a: 0 }
    return rightButton ? deps.getSecondaryColor() : deps.getColor()
  }

  function applyStroke(from: { x: number; y: number }, to: { x: number; y: number }): void {
    const doc = deps.getDoc()
    if (!doc) return
    const image = activeLayerImage(doc)
    const toolId: ToolId = deps.getTool()
    const brush: Brush = {
      size: deps.getBrushSize(),
      color: paintColor(),
      mask: deps.getSelection()?.mask ?? null,
    }
    if (toolId === 'pencil' || toolId === 'eraser') {
      if (pixelStrokes.length > 0) {
        const targets = mirroredPoints(to.x, to.y, doc)
        for (let index = 0; index < pixelStrokes.length; index += 1) {
          const target = targets[index] ?? targets[0]
          pixelStrokes[index].moveTo(target.x, target.y)
        }
      } else {
        const starts = mirroredPoints(from.x, from.y, doc)
        const ends = mirroredPoints(to.x, to.y, doc)
        for (let index = 0; index < starts.length; index += 1) {
          drawLine(image, starts[index].x, starts[index].y, ends[index].x, ends[index].y, brush)
        }
      }
      deps.invalidate()
      return
    }
    if (!stroke?.base) return
    image.data.set(stroke.base.data)
    deps.invalidate()
    const starts = mirroredPoints(stroke.start.x, stroke.start.y, doc)
    const ends = mirroredPoints(to.x, to.y, doc)
    for (let index = 0; index < starts.length; index += 1) {
      paintShape(image, toolId, starts[index], ends[index], brush)
    }
  }

  /** 为每个对称位置创建一个高亮笔触累加器。 */
  function startPixelStrokes(point: { x: number; y: number }): void {
    pixelStrokes = []
    const toolId: ToolId = deps.getTool()
    if (!(toolId === 'pencil' || toolId === 'eraser')) return
    if (!deps.getPixelPerfect() || deps.getBrushSize() !== 1) return
    const doc = deps.getDoc()
    if (!doc) return
    const image = activeLayerImage(doc)
    const strokeColor = paintColor()
    const mask = deps.getSelection()?.mask ?? null
    for (const position of mirroredPoints(point.x, point.y, doc)) {
      const accumulator = new PixelPerfectStroke(image, strokeColor, mask)
      accumulator.start(position.x, position.y)
      pixelStrokes.push(accumulator)
    }
  }

  function applyMove(point: { x: number; y: number }): void {
    const doc = deps.getDoc()
    const drag = moveDrag
    if (!doc || !drag) return
    const image = activeLayerImage(doc)
    image.data.set(drag.base.data)
    const dx = point.x - drag.start.x
    const dy = point.y - drag.start.y
    if (drag.mask) {
      clearSelection(image, drag.mask)
      pasteImage(image, drag.content, drag.origin.x + dx, drag.origin.y + dy)
      deps.setSelection(translateSelection(drag.mask, dx, dy))
    } else {
      pasteImage(image, drag.content, drag.origin.x + dx, drag.origin.y + dy)
    }
    deps.invalidate()
    deps.markDirty()
  }

  function onPointerDown(event: PointerEvent): void {
    const doc = deps.getDoc()
    if (!doc) return
    const point = deps.pixelFromEvent(event)
    if (!point) return
    if (deps.isPlaying()) deps.stopPlayback()
    const canvas = event.currentTarget as HTMLCanvasElement | null
    const tool = deps.getTool()

    // 空格加拖动、中键与 Alt+左键平移；右键用背景色绘制。
    if (event.button === 1 || deps.isSpaceDown() || (event.button === 0 && event.altKey)) {
      panning = { x: event.clientX, y: event.clientY }
      isPanning.value = true
      canvas?.setPointerCapture(event.pointerId)
      event.preventDefault()
      return
    }
    if (event.button !== 0 && event.button !== 2) return
    rightButton = event.button === 2
    if (tool === 'eyedropper') {
      // 左键取前景色，右键取背景色。
      deps.pickColor(point.x, point.y, rightButton)
      return
    }

    if (!rightButton && (tool === 'select' || tool === 'lasso')) {
      canvas?.setPointerCapture(event.pointerId)
      if (tool === 'select') {
        selectDrag = { start: point, current: point, add: event.shiftKey }
      } else {
        lassoDrag = { points: [point], add: event.shiftKey }
      }
      deps.render()
      return
    }
    if (!rightButton && tool === 'wand') {
      const picked = selectByColor(
        activeLayerImage(doc),
        point.x,
        point.y,
        deps.getFillTolerance(),
        deps.getFillContiguous(),
      )
      const current = deps.getSelection()
      deps.setSelection(event.shiftKey && current ? unionSelection(current, picked) : picked)
      deps.render()
      return
    }

    const layer = activeLayer(doc)
    if (!layer.visible || layer.opacity <= 0) return

    if (!rightButton && tool === 'move') {
      if (point.x < 0 || point.y < 0 || point.x >= doc.width || point.y >= doc.height) return
      const image = activeLayerImage(doc)
      canvas?.setPointerCapture(event.pointerId)
      deps.pushUndo()
      const current = deps.getSelection()
      if (current?.bounds) {
        const lifted = extractSelection(image, current)
        if (!lifted) return
        moveDrag = {
          base: cloneImage(image),
          content: lifted.image,
          origin: { x: lifted.x, y: lifted.y },
          mask: current,
          start: point,
        }
        clearSelection(image, current)
      } else {
        moveDrag = {
          base: createImage(doc.width, doc.height),
          content: cloneImage(image),
          origin: { x: 0, y: 0 },
          mask: null,
          start: point,
        }
        image.data.fill(0)
      }
      // 立即在零偏移处粘贴，能让“点击但不拖动”这一操作不丢内容。
      applyMove(point)
      deps.markDirty()
      deps.render()
      return
    }

    canvas?.setPointerCapture(event.pointerId)
    deps.pushUndo()
    const base =
      tool === 'line' || tool === 'rect' || tool === 'ellipse'
        ? cloneImage(activeLayerImage(doc))
        : null
    stroke = { start: point, last: point, base }
    if (tool === 'bucket') {
      floodFill(activeLayerImage(doc), point.x, point.y, paintColor(), deps.getFillTolerance(), {
        mask: deps.getSelection()?.mask ?? null,
        contiguous: deps.getFillContiguous(),
      })
      deps.invalidate()
    } else {
      startPixelStrokes(point)
      applyStroke(point, point)
    }
    deps.markDirty()
    deps.render()
  }

  function onPointerMove(event: PointerEvent): void {
    const point = deps.pixelFromEvent(event)
    deps.setHover(point)
    if (deps.isSampling()) deps.updateLoupe(event, point)
    if (panning) {
      deps.panBy(event.clientX - panning.x, event.clientY - panning.y)
      panning = { x: event.clientX, y: event.clientY }
      deps.scheduleRender()
      return
    }
    if (selectDrag) {
      deps.autoPanDuringDrag(event)
      const next = point
      if (next) selectDrag.current = next
      deps.scheduleRender()
      return
    }
    if (lassoDrag) {
      deps.autoPanDuringDrag(event)
      const next = point
      const last = lassoDrag.points[lassoDrag.points.length - 1]
      if (next && (next.x !== last.x || next.y !== last.y)) lassoDrag.points.push(next)
      deps.scheduleRender()
      return
    }
    if (moveDrag) {
      deps.autoPanDuringDrag(event)
      const next = point
      if (next) applyMove(next)
      deps.scheduleRender()
      return
    }
    if (stroke) {
      deps.autoPanDuringDrag(event)
      const next = point
      if (!next) return
      if (next.x === stroke.last.x && next.y === stroke.last.y) {
        deps.scheduleRender()
        return
      }
      applyStroke(stroke.last, next)
      stroke.last = next
      deps.markDirty()
      deps.scheduleRender()
      return
    }
    deps.scheduleRender()
  }

  function endStroke(event: PointerEvent): void {
    const canvas = event.currentTarget as HTMLCanvasElement | null
    if (canvas?.hasPointerCapture(event.pointerId)) canvas.releasePointerCapture(event.pointerId)
    const doc = deps.getDoc()
    if (selectDrag) {
      const drag = selectDrag
      selectDrag = null
      if (doc) {
        if (drag.start.x === drag.current.x && drag.start.y === drag.current.y) {
          if (!drag.add) deps.setSelection(null)
        } else {
          const next = selectionFromRect(
            doc.width,
            doc.height,
            drag.start.x,
            drag.start.y,
            drag.current.x,
            drag.current.y,
          )
          const current = deps.getSelection()
          deps.setSelection(drag.add && current ? unionSelection(current, next) : next)
        }
      }
    }
    if (lassoDrag) {
      const drag = lassoDrag
      lassoDrag = null
      if (doc && drag.points.length >= 3) {
        const next = selectionFromPolygon(doc.width, doc.height, drag.points)
        const current = deps.getSelection()
        deps.setSelection(drag.add && current ? unionSelection(current, next) : next)
      } else if (!drag.add) {
        deps.setSelection(null)
      }
    }
    stroke = null
    pixelStrokes = []
    moveDrag = null
    panning = null
    rightButton = false
    isPanning.value = false
    deps.render()
  }

  /** 有任何拖动或笔触正在进行时为 true。 */
  function hasDrag(): boolean {
    return Boolean(selectDrag || lassoDrag || moveDrag || stroke || panning)
  }

  /** Escape 与窗口失焦会丢弃进行中的拖动，且不触碰画面。 */
  function cancelInteraction(): void {
    selectDrag = null
    lassoDrag = null
    moveDrag = null
    stroke = null
    pixelStrokes = []
    panning = null
    rightButton = false
    isPanning.value = false
  }

  function releaseRight(): void {
    rightButton = false
  }

  function onPointerLeave(): void {
    deps.setHover(null)
    deps.clearLoupe()
    deps.render()
  }

  /** 选区工具的拖动预览，绘制在画面之后。 */
  function renderSelection(
    ctx: CanvasRenderingContext2D,
    origin: { x: number; y: number },
    z: number,
  ): void {
    if (selectDrag) {
      const left = Math.min(selectDrag.start.x, selectDrag.current.x)
      const right = Math.max(selectDrag.start.x, selectDrag.current.x)
      const top = Math.min(selectDrag.start.y, selectDrag.current.y)
      const bottom = Math.max(selectDrag.start.y, selectDrag.current.y)
      ctx.save()
      ctx.beginPath()
      ctx.rect(
        origin.x + left * z + 0.5,
        origin.y + top * z + 0.5,
        (right - left + 1) * z - 1,
        (bottom - top + 1) * z - 1,
      )
      dashedStroke(ctx)
      ctx.restore()
      return
    }
    if (lassoDrag && lassoDrag.points.length > 1) {
      ctx.save()
      ctx.beginPath()
      const first = lassoDrag.points[0]
      ctx.moveTo(origin.x + (first.x + 0.5) * z, origin.y + (first.y + 0.5) * z)
      for (let index = 1; index < lassoDrag.points.length; index += 1) {
        const point = lassoDrag.points[index]
        ctx.lineTo(origin.x + (point.x + 0.5) * z, origin.y + (point.y + 0.5) * z)
      }
      ctx.closePath()
      dashedStroke(ctx)
      ctx.restore()
      return
    }
    const sel = deps.getSelection()
    const bounds = sel?.bounds
    if (!sel || !bounds) return
    // 非常大的遮罩只用其包围盒概括；逐条追踪边线
    // 在数兆像素的文档上，代价会超过一帧其余部分的总和。
    if (bounds.w * bounds.h > 262_144) {
      ctx.save()
      ctx.beginPath()
      ctx.rect(
        origin.x + bounds.x * z + 0.5,
        origin.y + bounds.y * z + 0.5,
        bounds.w * z - 1,
        bounds.h * z - 1,
      )
      dashedStroke(ctx)
      ctx.restore()
      return
    }
    ctx.save()
    ctx.beginPath()
    for (let y = bounds.y; y < bounds.y + bounds.h; y += 1) {
      for (let x = bounds.x; x < bounds.x + bounds.w; x += 1) {
        const index = y * sel.width + x
        if (!sel.mask[index]) continue
        const left = origin.x + x * z + 0.5
        const top = origin.y + y * z + 0.5
        const right = left + z
        const bottom = top + z
        if (x === 0 || !sel.mask[index - 1]) {
          ctx.moveTo(left, top)
          ctx.lineTo(left, bottom)
        }
        if (x === sel.width - 1 || !sel.mask[index + 1]) {
          ctx.moveTo(right, top)
          ctx.lineTo(right, bottom)
        }
        if (y === 0 || !sel.mask[index - sel.width]) {
          ctx.moveTo(left, top)
          ctx.lineTo(right, top)
        }
        if (y === sel.height - 1 || !sel.mask[index + sel.width]) {
          ctx.moveTo(left, bottom)
          ctx.lineTo(right, bottom)
        }
      }
    }
    dashedStroke(ctx)
    ctx.restore()
  }

  return {
    isPanning,
    onPointerDown,
    onPointerMove,
    endStroke,
    onPointerLeave,
    renderSelection,
    hasDrag,
    cancelInteraction,
    releaseRight,
  }
}
