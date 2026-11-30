/**
 * 帧时间线：选区、增删、时序、标签、播放，以及
 * 帧缩略图。它通过 getter 作用于活动文档，因此页面只需
 * 接入那些触及自身状态的回调。
 */
import { nextTick, ref } from 'vue'
import type { ComponentPublicInstance } from 'vue'
import { addFrame, layerById, layerFrame, removeFrame, uniformFrameDuration } from './document'
import type { EditorDoc } from './document'

export interface TimelineDeps {
  getDoc: () => EditorDoc | null
  frameCount: () => number
  /** 通知基于帧的计算属性重新读取文档。 */
  bumpFrames: () => void
  invalidate: () => void
  markDirty: () => void
  render: () => void
  pushUndo: () => void
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value))
}

export function createTimeline(deps: TimelineDeps) {
  const playing = ref(false)
  /** 帧×图层矩阵的缩略图：键是 layerId:frame。 */
  const layerCanvases = new Map<string, HTMLCanvasElement>()
  const layerRefs = new Map<string, (el: Element | ComponentPublicInstance | null) => void>()
  let timer: ReturnType<typeof setTimeout> | null = null

  function stopPlayback(): void {
    playing.value = false
    if (timer) {
      clearTimeout(timer)
      timer = null
    }
    deps.render()
  }

  function startPlayback(): void {
    const doc = deps.getDoc()
    if (!doc || doc.frameCount <= 1) return
    playing.value = true
    if (timer) clearTimeout(timer)
    const tick = () => {
      const current = deps.getDoc()
      if (!current || !playing.value) {
        stopPlayback()
        return
      }
      current.activeFrame = (current.activeFrame + 1) % current.frameCount
      deps.bumpFrames()
      deps.render()
      const hold = current.frameDurations[current.activeFrame] ?? uniformFrameDuration(current.fps)
      timer = setTimeout(tick, Math.max(16, hold))
    }
    const first = doc.frameDurations[doc.activeFrame] ?? uniformFrameDuration(doc.fps)
    timer = setTimeout(tick, Math.max(16, first))
  }

  function togglePlayback(): void {
    if (playing.value) stopPlayback()
    else startPlayback()
  }

  /** 停止计时器但不重绘；在页面卸载时使用。 */
  function dispose(): void {
    playing.value = false
    if (timer) {
      clearTimeout(timer)
      timer = null
    }
  }

  function selectFrame(index: number): void {
    const doc = deps.getDoc()
    if (!doc) return
    if (playing.value) stopPlayback()
    if (index < 0 || index >= doc.frameCount || index === doc.activeFrame) return
    doc.activeFrame = index
    deps.bumpFrames()
    deps.render()
  }

  function duplicateFrame(): void {
    const doc = deps.getDoc()
    if (!doc) return
    deps.pushUndo()
    addFrame(doc, true)
    deps.invalidate()
    deps.bumpFrames()
    deps.markDirty()
    deps.render()
  }

  function deleteFrame(): void {
    const doc = deps.getDoc()
    if (!doc || doc.frameCount <= 1) return
    deps.pushUndo()
    if (!removeFrame(doc, doc.activeFrame)) return
    deps.invalidate()
    deps.bumpFrames()
    deps.markDirty()
    deps.render()
  }

  function setFps(event: Event): void {
    const doc = deps.getDoc()
    if (!doc) return
    const value = clamp(Math.round(Number((event.target as HTMLInputElement).value) || 8), 1, 60)
    doc.fps = value
    // 基准速率负责统一时序；显式的逐帧停留时间会覆盖它。
    doc.frameDurations = Array.from({ length: doc.frameCount }, () => uniformFrameDuration(value))
    if (playing.value) {
      stopPlayback()
      startPlayback()
    }
    deps.bumpFrames()
    deps.render()
  }

  function setFrameDuration(event: Event): void {
    const doc = deps.getDoc()
    if (!doc) return
    const value = clamp(
      Math.round(Number((event.target as HTMLInputElement).value) || uniformFrameDuration(doc.fps)),
      10,
      10000,
    )
    doc.frameDurations[doc.activeFrame] = value
    if (playing.value) {
      stopPlayback()
      startPlayback()
    }
    deps.bumpFrames()
    deps.render()
  }

  function setTags(event: Event): void {
    const doc = deps.getDoc()
    if (!doc) return
    const tags = (event.target as HTMLInputElement).value
      .split(/[,，]/)
      .map((tag) => tag.trim())
      .filter(Boolean)
    doc.tags = Array.from(new Set(tags)).slice(0, 12)
    deps.bumpFrames()
  }

  /** 矩阵里单个图层、单帧的缩略图。 */
  function paintLayerThumb(canvas: HTMLCanvasElement, layerId: string, frame: number): void {
    const doc = deps.getDoc()
    const layer = doc ? layerById(doc, layerId) : undefined
    if (!doc || !layer) return
    const image = layerFrame(layer, Math.min(frame, doc.frameCount - 1))
    if (canvas.width !== doc.width || canvas.height !== doc.height) {
      canvas.width = doc.width
      canvas.height = doc.height
    }
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    const data = ctx.createImageData(image.width, image.height)
    data.data.set(image.data)
    ctx.putImageData(data, 0, 0)
  }

  function renderLayerThumbs(): void {
    for (const [key, canvas] of layerCanvases) {
      const split = key.lastIndexOf(':')
      if (split < 0) continue
      const layerId = key.slice(0, split)
      const frame = Number(key.slice(split + 1))
      if (Number.isFinite(frame)) paintLayerThumb(canvas, layerId, frame)
    }
  }

  /** 稳定的按“图层+帧”ref 回调，避免每次渲染重新绑定。 */
  function layerThumbRef(
    layerId: string,
    frame: number,
  ): (el: Element | ComponentPublicInstance | null) => void {
    const key = `${layerId}:${frame}`
    let callback = layerRefs.get(key)
    if (!callback) {
      callback = (el) => {
        const canvas = el instanceof HTMLCanvasElement ? el : null
        if (canvas) {
          layerCanvases.set(key, canvas)
          paintLayerThumb(canvas, layerId, frame)
        } else {
          layerCanvases.delete(key)
        }
      }
      layerRefs.set(key, callback)
    }
    return callback
  }

  /** 在下一次 DOM 更新后重绘每个已挂载的缩略图。 */
  function refreshThumbs(): void {
    void nextTick(() => {
      renderLayerThumbs()
    })
  }

  return {
    playing,
    selectFrame,
    duplicateFrame,
    deleteFrame,
    setFps,
    setFrameDuration,
    setTags,
    stopPlayback,
    startPlayback,
    togglePlayback,
    layerThumbRef,
    refreshThumbs,
    dispose,
  }
}
