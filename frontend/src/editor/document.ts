/**
 * 编辑器的文档模型：固定尺寸的栅格、有序的图层，以及
 * 一条动画时间线。每个图层按帧各持一个缓冲，因此帧始终
 * 按结构对齐，合成就是一次逐帧的简单遍历。
 */
import { blendOver, cloneImage, createImage } from './pixels'
import type { PixelImage } from './pixels'
import { newID } from '../lib/utils'

export interface Layer {
  id: string
  name: string
  visible: boolean
  /** 0..1 */
  opacity: number
  /** 每帧一张图像；长度始终等于 doc.frameCount。 */
  frames: PixelImage[]
}

export interface EditorDoc {
  width: number
  height: number
  layers: Layer[]
  activeLayerId: string
  frameCount: number
  activeFrame: number
  /** 播放速率；导出动画标签时也是默认值。 */
  fps: number
  /** 每帧的停留时间（毫秒）；每帧始终有一条记录。 */
  frameDurations: number[]
  /** 随下一次图集版本保存的切片名。 */
  tags: string[]
}

/** 在 `fps` 下每帧的统一停留时间，取整数毫秒。 */
export function uniformFrameDuration(fps: number): number {
  return Math.max(1, Math.round(1000 / Math.max(1, Math.round(fps) || 8)))
}

export function createLayer(name: string, width: number, height: number, frameCount = 1): Layer {
  const count = Math.max(1, Math.floor(frameCount))
  return {
    id: newID(),
    name,
    visible: true,
    opacity: 1,
    frames: Array.from({ length: count }, () => createImage(width, height)),
  }
}

export function createDoc(width: number, height: number, fps = 8): EditorDoc {
  const w = Math.max(1, Math.min(4096, Math.floor(width)))
  const h = Math.max(1, Math.min(4096, Math.floor(height)))
  const base = createLayer('图层 1', w, h, 1)
  const rate = Math.max(1, Math.min(60, Math.round(fps) || 8))
  return {
    width: w,
    height: h,
    layers: [base],
    activeLayerId: base.id,
    frameCount: 1,
    activeFrame: 0,
    fps: rate,
    frameDurations: [uniformFrameDuration(rate)],
    tags: [],
  }
}

export function activeLayer(doc: EditorDoc): Layer {
  return doc.layers.find((layer) => layer.id === doc.activeLayerId) ?? doc.layers[doc.layers.length - 1]
}

export function layerById(doc: EditorDoc, id: string): Layer | undefined {
  return doc.layers.find((layer) => layer.id === id)
}

export function layerFrame(layer: Layer, frame: number): PixelImage {
  return layer.frames[frame] ?? layer.frames[0]
}

/** 绘图工具所编辑的缓冲：当前帧上的当前图层。 */
export function activeLayerImage(doc: EditorDoc): PixelImage {
  return layerFrame(activeLayer(doc), doc.activeFrame)
}

/** 自下而上合成某一帧的可见图层，并遵循图层不透明度。 */
export function compositeDoc(doc: EditorDoc, frame = doc.activeFrame): PixelImage {
  const out = createImage(doc.width, doc.height)
  for (const layer of doc.layers) {
    if (!layer.visible || layer.opacity <= 0) continue
    blendOver(out.data, layerFrame(layer, frame).data, layer.opacity)
  }
  return out
}

/**
 * 把 `src` 按偏移叠加到 `dst` 上，使用源覆盖模式。重叠部分只裁剪
 * 一次，然后按扁平索引遍历，因此大块粘贴不会为
 * 每个像素都付出边界检查和颜色对象的开销。
 */
export function blit(dst: PixelImage, src: PixelImage, offsetX = 0, offsetY = 0): void {
  const x0 = Math.max(0, offsetX)
  const y0 = Math.max(0, offsetY)
  const x1 = Math.min(dst.width, offsetX + src.width)
  const y1 = Math.min(dst.height, offsetY + src.height)
  if (x1 <= x0 || y1 <= y0) return
  const dstData = dst.data
  const srcData = src.data
  for (let y = y0; y < y1; y += 1) {
    let s = ((y - offsetY) * src.width + (x0 - offsetX)) * 4
    let d = (y * dst.width + x0) * 4
    for (let x = x0; x < x1; x += 1) {
      const a = srcData[s + 3]
      if (a === 255) {
        dstData[d] = srcData[s]
        dstData[d + 1] = srcData[s + 1]
        dstData[d + 2] = srcData[s + 2]
        dstData[d + 3] = 255
      } else if (a > 0) {
        const sa = a / 255
        const da = dstData[d + 3] / 255
        const outA = sa + da * (1 - sa)
        if (outA > 0) {
          const keep = da * (1 - sa)
          dstData[d] = Math.round((srcData[s] * sa + dstData[d] * keep) / outA)
          dstData[d + 1] = Math.round((srcData[s + 1] * sa + dstData[d + 1] * keep) / outA)
          dstData[d + 2] = Math.round((srcData[s + 2] * sa + dstData[d + 2] * keep) / outA)
          dstData[d + 3] = Math.round(outA * 255)
        }
      }
      s += 4
      d += 4
    }
  }
}

/* --------------------------------------------------------------- 帧 */

/**
 * 在当前帧之后插入一帧。默认复制当前帧，
 * 与动画师细化既有姿势的方式一致。
 */
export function addFrame(doc: EditorDoc, copyCurrent = true): number {
  const index = Math.min(doc.activeFrame + 1, doc.frameCount)
  const hold = doc.frameDurations[doc.activeFrame] ?? uniformFrameDuration(doc.fps)
  for (const layer of doc.layers) {
    const source = layerFrame(layer, doc.activeFrame)
    layer.frames.splice(index, 0, copyCurrent ? cloneImage(source) : createImage(doc.width, doc.height))
  }
  doc.frameDurations.splice(index, 0, hold)
  doc.frameCount += 1
  doc.activeFrame = index
  return index
}

export function removeFrame(doc: EditorDoc, index: number): boolean {
  if (doc.frameCount <= 1 || index < 0 || index >= doc.frameCount) return false
  for (const layer of doc.layers) layer.frames.splice(index, 1)
  doc.frameDurations.splice(index, 1)
  if (doc.frameDurations.length === 0) doc.frameDurations.push(uniformFrameDuration(doc.fps))
  doc.frameCount -= 1
  doc.activeFrame = Math.min(doc.activeFrame, doc.frameCount - 1)
  return true
}

/* --------------------------------------------------------------- 历史 */

/** 用于撤销的、不可变的逐图层像素副本与图层元数据。 */
export interface DocSnapshot {
  width: number
  height: number
  activeLayerId: string
  activeFrame: number
  layers: Array<Pick<Layer, 'id' | 'name' | 'visible' | 'opacity'> & { frames: PixelImage[] }>
  frameDurations: number[]
  tags: string[]
}

export function snapshotDoc(doc: EditorDoc): DocSnapshot {
  return {
    width: doc.width,
    height: doc.height,
    activeLayerId: doc.activeLayerId,
    activeFrame: doc.activeFrame,
    layers: doc.layers.map((layer) => ({
      id: layer.id,
      name: layer.name,
      visible: layer.visible,
      opacity: layer.opacity,
      frames: layer.frames.map(cloneImage),
    })),
    frameDurations: [...doc.frameDurations],
    tags: [...doc.tags],
  }
}

export function restoreDoc(doc: EditorDoc, snapshot: DocSnapshot): void {
  doc.layers = snapshot.layers.map((layer) => ({
    id: layer.id,
    name: layer.name,
    visible: layer.visible,
    opacity: layer.opacity,
    frames: layer.frames.map(cloneImage),
  }))
  doc.width = snapshot.width
  doc.height = snapshot.height
  doc.activeLayerId = snapshot.activeLayerId
  doc.frameCount = doc.layers[0]?.frames.length ?? 1
  doc.activeFrame = Math.min(snapshot.activeFrame, doc.frameCount - 1)
  const fallback = uniformFrameDuration(doc.fps)
  doc.frameDurations = Array.from(
    { length: doc.frameCount },
    (_, index) => snapshot.frameDurations?.[index] ?? fallback,
  )
  doc.tags = [...(snapshot.tags ?? [])]
}

/** 用图集切出的单元格替换每个图层的每一帧。 */
export function applySlices(doc: EditorDoc, slices: PixelImage[]): boolean {
  if (slices.length === 0) return false
  const width = slices[0].width
  const height = slices[0].height
  if (doc.layers.length === 0) {
    const layer = createLayer('图层 1', width, height, slices.length)
    layer.frames = slices.map(cloneImage)
    doc.layers.push(layer)
    doc.activeLayerId = layer.id
  }
  doc.width = width
  doc.height = height
  doc.frameCount = slices.length
  doc.activeFrame = 0
  doc.frameDurations = Array.from({ length: slices.length }, () => uniformFrameDuration(doc.fps))
  doc.layers.forEach((layer, index) => {
    layer.frames = slices.map((slice) =>
      index === 0 ? cloneImage(slice) : createImage(width, height),
    )
  })
  return true
}

/** 在 `id` 正上方插入它的副本，并返回新图层。 */
export function duplicateLayer(doc: EditorDoc, id: string): Layer | null {
  const index = doc.layers.findIndex((layer) => layer.id === id)
  if (index < 0) return null
  const source = doc.layers[index]
  const copy: Layer = {
    id: newID(),
    name: `${source.name} 副本`,
    visible: source.visible,
    opacity: source.opacity,
    frames: source.frames.map(cloneImage),
  }
  doc.layers.splice(index + 1, 0, copy)
  return copy
}

/** 在层栈中移动一个图层；`delta` 为 +1 表示向上。 */
export function moveLayer(doc: EditorDoc, id: string, delta: number): boolean {
  const index = doc.layers.findIndex((layer) => layer.id === id)
  if (index < 0) return false
  const target = index + delta
  if (target < 0 || target >= doc.layers.length) return false
  const [layer] = doc.layers.splice(index, 1)
  doc.layers.splice(target, 0, layer)
  return true
}

/**
 * 把一个图层合成到其下方图层上，遵循其不透明度，然后移除
 * 它。拒绝向下合并最底层：下面没有可合并的目标。
 */
export function mergeLayerDown(doc: EditorDoc, id: string): boolean {
  const index = doc.layers.findIndex((layer) => layer.id === id)
  if (index <= 0) return false
  const upper = doc.layers[index]
  const lower = doc.layers[index - 1]
  for (let frame = 0; frame < doc.frameCount; frame += 1) {
    const src = layerFrame(upper, frame)
    const dst = layerFrame(lower, frame)
    const opacity = upper.visible ? upper.opacity : 0
    if (opacity <= 0) continue
    blendOver(dst.data, src.data, opacity)
  }
  doc.layers.splice(index, 1)
  doc.activeLayerId = lower.id
  return true
}

/**
 * 把 `id` 放到面板所绘的“从上到下”列表中的 `toVisual` 位置。以视觉顺序
 * 处理能让拖放符合直觉：数组是按从下到上存储的，
 * 直接的拼接会把行移到与拖放相反的方向。
 */
export function reorderLayers(doc: EditorDoc, id: string, toVisual: number): boolean {
  const visual = [...doc.layers].reverse()
  const from = visual.findIndex((layer) => layer.id === id)
  if (from < 0) return false
  const target = Math.max(0, Math.min(visual.length - 1, toVisual))
  if (from === target) return false
  const [layer] = visual.splice(from, 1)
  visual.splice(target, 0, layer)
  doc.layers = visual.reverse()
  return true
}
