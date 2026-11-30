/**
 * 像素编辑器的系统剪贴板桥接。PNG 数据以
 * Blob 交换（绝不使用 base64），且只在复制/粘贴期间存在。
 * 每个入口都是尽力而为：WebView2、普通浏览器与测试
 * 环境都会报告剪贴板功能不可用，而不是抛错。
 */
import { type PixelImage } from './pixels'

function canvasFromImage(image: PixelImage): HTMLCanvasElement | null {
  try {
    const canvas = document.createElement('canvas')
    canvas.width = image.width
    canvas.height = image.height
    const ctx = canvas.getContext('2d')
    if (!ctx) return null
    const frame = ctx.createImageData(image.width, image.height)
    frame.data.set(image.data)
    ctx.putImageData(frame, 0, 0)
    return canvas
  } catch {
    return null
  }
}

/** 把像素缓冲编码为系统剪贴板用的 PNG Blob。 */
export function imageToBlob(image: PixelImage): Promise<Blob | null> {
  const canvas = canvasFromImage(image)
  if (!canvas) return Promise.resolve(null)
  return new Promise((resolve) => {
    try {
      canvas.toBlob((blob) => resolve(blob), 'image/png')
    } catch {
      resolve(null)
    }
  })
}

/** 把 PNG（或任何浏览器支持的图像）Blob 解码为直通 RGBA。 */
export async function blobToImage(blob: Blob): Promise<PixelImage | null> {
  try {
    const bitmap = await createImageBitmap(blob)
    const canvas = document.createElement('canvas')
    canvas.width = bitmap.width
    canvas.height = bitmap.height
    const ctx = canvas.getContext('2d')
    if (!ctx) return null
    ctx.imageSmoothingEnabled = false
    ctx.drawImage(bitmap, 0, 0)
    const data = ctx.getImageData(0, 0, bitmap.width, bitmap.height)
    bitmap.close?.()
    return { width: bitmap.width, height: bitmap.height, data: data.data }
  } catch {
    return null
  }
}

export function canWriteClipboardImage(): boolean {
  return (
    typeof navigator !== 'undefined' &&
    typeof navigator.clipboard !== 'undefined' &&
    typeof navigator.clipboard.write === 'function' &&
    typeof ClipboardItem !== 'undefined'
  )
}

/** 尽力执行 PNG 复制。平台不允许时返回 false。 */
export async function writeImageToClipboard(image: PixelImage): Promise<boolean> {
  if (!canWriteClipboardImage()) return false
  const blob = await imageToBlob(image)
  if (!blob) return false
  try {
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })])
    return true
  } catch {
    return false
  }
}

/** 原生粘贴事件携带的图像（无需权限提示）。 */
export function imageFromPasteEvent(event: ClipboardEvent): Promise<PixelImage | null> {
  const data = event.clipboardData
  if (!data) return Promise.resolve(null)
  for (const item of Array.from(data.items ?? [])) {
    if (!item.type.startsWith('image/')) continue
    const file = item.getAsFile()
    if (file) return blobToImage(file)
  }
  return Promise.resolve(null)
}
