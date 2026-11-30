/**
 * 把素材带入编辑器文档：源图像、每帧一张 PNG，
 * 以及版本/缩略图的回退。这里的一切都作用于
 * 交给它的文档，因此页面只需对结果做出反应。
 */
import { createImage } from './pixels'
import type { PixelImage } from './pixels'
import { blit, uniformFrameDuration } from './document'
import type { EditorDoc } from './document'
import { platform } from '../platform'
import type { Asset } from '../domain/types'

export function loadImage(url: string): Promise<HTMLImageElement | null> {
  return new Promise((resolve) => {
    try {
      const image = new Image()
      image.onload = () => resolve(image)
      image.onerror = () => resolve(null)
      image.src = url
    } catch {
      resolve(null)
    }
  })
}

/** 把素材源栅格化为文档尺寸的缓冲（最近邻）。 */
export function rasterize(
  image: HTMLImageElement,
  width: number,
  height: number,
): PixelImage | null {
  try {
    const canvas = document.createElement('canvas')
    canvas.width = width
    canvas.height = height
    const ctx = canvas.getContext('2d')
    if (!ctx) return null
    ctx.imageSmoothingEnabled = false
    ctx.drawImage(image, 0, 0, width, height)
    const data = ctx.getImageData(0, 0, width, height)
    return { width, height, data: data.data }
  } catch {
    return null
  }
}

/** 把文档扩展到存储的帧数，且不丢弃已有编辑。 */
export function ensureFrameSlots(doc: EditorDoc, count: number): void {
  doc.frameCount = Math.max(1, Math.min(256, count))
  const fallback = uniformFrameDuration(doc.fps)
  doc.frameDurations = Array.from(
    { length: doc.frameCount },
    (_, index) => doc.frameDurations[index] ?? fallback,
  )
  for (const layer of doc.layers) {
    while (layer.frames.length < doc.frameCount) layer.frames.push(createImage(doc.width, doc.height))
    if (layer.frames.length > doc.frameCount) layer.frames.length = doc.frameCount
  }
}

/** 把 frames/NNN.png 载入第一层的每一帧。 */
export async function loadAnimationFrames(
  assetId: string,
  doc: EditorDoc,
  onChanged: () => void,
): Promise<number> {
  const base = doc.layers[0]
  if (!base) return 0
  const images = await Promise.all(
    Array.from({ length: doc.frameCount }, async (_, index) => {
      try {
        const url = await platform.assetURL(assetId, `frames/${String(index).padStart(3, '0')}.png`)
        const image = await loadImage(url)
        return image ? rasterize(image, doc.width, doc.height) : null
      } catch {
        return null
      }
    }),
  )
  let loaded = 0
  images.forEach((pixels, index) => {
    if (!pixels || !base.frames[index]) return
    blit(base.frames[index], pixels)
    loaded += 1
  })
  if (loaded > 0) onChanged()
  return loaded
}

export async function loadSource(
  assetId: string,
  doc: EditorDoc,
  onSource: (pixels: PixelImage) => void,
  onChanged: () => void,
): Promise<boolean> {
  try {
    const source = await platform.assetSource(assetId)
    const image = await loadImage(source.url)
    if (!image || doc.layers.length === 0) return false
    const pixels = rasterize(image, doc.width, doc.height)
    if (!pixels) return false
    onSource(pixels)
    blit(doc.layers[0].frames[0], pixels)
    onChanged()
    return true
  } catch {
    // 当源不可读时，空白画布是一个合法的起点。
    return false
  }
}

/** 最后的兜底：当前版本图像，其次是缩略图。 */
export async function loadVersionFallback(
  asset: Asset,
  doc: EditorDoc,
  onSource: (pixels: PixelImage) => void,
  onChanged: () => void,
): Promise<boolean> {
  if (doc.layers.length === 0) return false
  const candidates: string[] = []
  if (asset.currentVersion) candidates.push(`versions/${asset.currentVersion}/output.png`)
  candidates.push('thumb.png')
  for (const file of candidates) {
    try {
      const url = await platform.assetURL(asset.id, file)
      const image = await loadImage(url)
      if (!image) continue
      const pixels = rasterize(image, doc.width, doc.height)
      if (!pixels) continue
      onSource(pixels)
      blit(doc.layers[0].frames[0], pixels)
      onChanged()
      return true
    } catch {
      // 尝试下一个候选
    }
  }
  return false
}
