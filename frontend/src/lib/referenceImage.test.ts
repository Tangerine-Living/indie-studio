import { afterEach, describe, expect, it, vi } from 'vitest'
import { referenceFileDimensions, referenceFromFile, referenceFromURL } from './referenceImage'
import { loadImage } from '../editor/load'

vi.mock('../editor/load', () => ({ loadImage: vi.fn() }))
const PNG = 'data:image/png;base64,AA=='

function pngHeader(width: number, height: number): ArrayBuffer {
  const bytes = new Uint8Array(24)
  bytes.set([137, 80, 78, 71, 13, 10, 26, 10, 0, 0, 0, 13, 73, 72, 68, 82])
  const view = new DataView(bytes.buffer)
  view.setUint32(16, width)
  view.setUint32(20, height)
  return bytes.buffer
}

function image(width: number, height: number): HTMLImageElement {
  return { naturalWidth: width, naturalHeight: height } as HTMLImageElement
}

afterEach(() => { vi.restoreAllMocks(); vi.mocked(loadImage).mockReset() })

describe('reference image input', () => {
  it('reads PNG and JPEG dimensions before decoding', () => {
    expect(referenceFileDimensions(pngHeader(768, 512))).toEqual({ width: 768, height: 512 })
    const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0, 4, 0, 0, 0xff, 0xc0, 0, 8, 8, 2, 0, 3, 0, 0])
    expect(referenceFileDimensions(jpeg.buffer)).toEqual({ width: 768, height: 512 })
  })

  it('rejects unknown, truncated, zero-size and oversized input headers', () => {
    expect(() => referenceFileDimensions(new ArrayBuffer(2))).toThrow('PNG 或 JPEG')
    expect(() => referenceFileDimensions(pngHeader(0, 10))).toThrow()
    expect(() => referenceFileDimensions(pngHeader(9000, 10))).toThrow('过大')
    expect(() => referenceFileDimensions(pngHeader(8192, 8192))).toThrow('过大')
    const truncated = new Uint8Array([0xff, 0xd8, 0xff, 0xc0, 0, 8, 8, 2])
    expect(() => referenceFileDimensions(truncated.buffer)).toThrow('PNG 或 JPEG')
  })

  it('rejects oversized files without reading or decoding them', async () => {
    const arrayBuffer = vi.fn()
    await expect(referenceFromFile({ size: 13 * 1024 * 1024, arrayBuffer } as unknown as File)).rejects.toThrow('12 MB')
    expect(arrayBuffer).not.toHaveBeenCalled()
    expect(loadImage).not.toHaveBeenCalled()
  })

  it('preserves the previous image when a replacement cannot be decoded', async () => {
    vi.mocked(loadImage).mockResolvedValue(null)
    await expect(referenceFromURL('unreadable', 'test')).rejects.toThrow('重新选择')
  })

  it('keeps the reference at its own size and releases the temporary canvas', async () => {
    vi.mocked(loadImage).mockResolvedValue(image(512, 256))
    const drawImage = vi.fn()
    const canvas = document.createElement('canvas')
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage, imageSmoothingEnabled: true } as unknown as CanvasRenderingContext2D)
    vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue(PNG)
    const create = document.createElement.bind(document)
    vi.spyOn(document, 'createElement').mockImplementation(((tag: string) => tag === 'canvas' ? canvas : create(tag)) as typeof document.createElement)

    const result = await referenceFromURL('blob:reference', 'landscape')
    // 参考图只作风格参考，不缩到输出尺寸。
    expect(result).toMatchObject({ name: 'landscape', width: 512, height: 256, dataURL: PNG })
    expect(drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 512, 256)
    expect(canvas.width).toBe(0)
    expect(canvas.height).toBe(0)
  })

  it('rejects a decoded image whose real size exceeds the budget', async () => {
    vi.mocked(loadImage).mockResolvedValue(image(9000, 10))
    await expect(referenceFromURL('blob:huge', 'huge')).rejects.toThrow('过大')
  })
})
