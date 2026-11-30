import { loadImage } from '../editor/load'

/** 只保存在内存草稿中；作为文生图的风格参考，不改变输出尺寸。 */
export interface ReferenceImage {
  name: string
  dataURL: string
  width: number
  height: number
}

const MAX_FILE_BYTES = 12 * 1024 * 1024
const MAX_DATA_URL = 16 * 1024 * 1024
const MAX_SIDE = 8192
const MAX_PIXELS = 16 * 1024 * 1024

function checkDimensions(width: number, height: number): void {
  if (!Number.isInteger(width) || !Number.isInteger(height) || width < 1 || height < 1) {
    throw new Error('无法读取参考图尺寸')
  }
  if (width > MAX_SIDE || height > MAX_SIDE || width * height > MAX_PIXELS) {
    throw new Error('参考图过大，请先缩小到单边 8192 像素、总计 1600 万像素以内')
  }
}

/** 在浏览器解码前检查 PNG / JPEG 的真实头部，不依赖扩展名或 MIME。 */
export function referenceFileDimensions(buffer: ArrayBuffer): { width: number; height: number } {
  const bytes = new Uint8Array(buffer)
  const view = new DataView(buffer)
  let width = 0, height = 0
  if (bytes.length >= 24 && view.getUint32(0) === 0x89504e47 && view.getUint32(4) === 0x0d0a1a0a && view.getUint32(12) === 0x49484452) {
    width = view.getUint32(16)
    height = view.getUint32(20)
  } else if (bytes.length >= 4 && bytes[0] === 0xff && bytes[1] === 0xd8) {
    let offset = 2
    while (offset + 4 <= bytes.length) {
      if (bytes[offset++] !== 0xff) break
      while (offset < bytes.length && bytes[offset] === 0xff) offset++
      const marker = bytes[offset++]
      if (marker === 0xda || marker === 0xd9) break
      if (marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) continue
      if (offset + 2 > bytes.length) break
      const length = view.getUint16(offset)
      if (length < 2 || offset + length > bytes.length) break
      if ([0xc0, 0xc1, 0xc2, 0xc3, 0xc5, 0xc6, 0xc7, 0xc9, 0xca, 0xcb, 0xcd, 0xce, 0xcf].includes(marker)) {
        if (length < 8) break
        height = view.getUint16(offset + 3)
        width = view.getUint16(offset + 5)
        break
      }
      offset += length
    }
  }
  if (!width || !height) throw new Error('请选择有效的 PNG 或 JPEG 图片')
  checkDimensions(width, height)
  return { width, height }
}

function pngFromImage(image: HTMLImageElement, width: number, height: number): string {
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  try {
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('无法读取参考图')
    const scale = Math.min(width / image.naturalWidth, height / image.naturalHeight)
    const w = Math.max(1, Math.round(image.naturalWidth * scale))
    const h = Math.max(1, Math.round(image.naturalHeight * scale))
    ctx.imageSmoothingEnabled = false
    ctx.drawImage(image, Math.floor((width - w) / 2), Math.floor((height - h) / 2), w, h)
    const data = canvas.toDataURL('image/png')
    if (!data.startsWith('data:image/png;base64,') || data.length > MAX_DATA_URL) {
      throw new Error('参考图数据过大，请先缩小图片')
    }
    return data
  } finally {
    // 释放临时像素缓冲；草稿只保留编码后的图片。
    canvas.width = 0
    canvas.height = 0
  }
}

export async function referenceFromURL(url: string, name: string): Promise<ReferenceImage> {
  const image = await loadImage(url)
  if (!image) throw new Error('无法读取参考图，请重新选择')
  checkDimensions(image.naturalWidth, image.naturalHeight)
  return {
    name,
    width: image.naturalWidth,
    height: image.naturalHeight,
    dataURL: pngFromImage(image, image.naturalWidth, image.naturalHeight),
  }
}

export async function referenceFromFile(file: File): Promise<ReferenceImage> {
  if (file.size > MAX_FILE_BYTES) throw new Error('参考图文件超过 12 MB，请先压缩或缩小')
  if (!file.size) throw new Error('图片文件为空')
  referenceFileDimensions(await file.arrayBuffer())
  const url = URL.createObjectURL(file)
  try {
    return await referenceFromURL(url, file.name)
  } finally {
    URL.revokeObjectURL(url)
  }
}
