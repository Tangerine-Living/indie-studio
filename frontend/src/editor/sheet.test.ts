import { describe, expect, it } from 'vitest'
import { composeSheet, frameOrigin, sheetInfoFor, sheetSize } from './sheet'
import { createImage, pixelAt, setPixel } from './pixels'

const RED = { r: 255, g: 0, b: 0, a: 255 }
const BLUE = { r: 0, g: 0, b: 255, a: 255 }

describe('sprite sheets', () => {
  it('computes packed sheet dimensions', () => {
    expect(sheetSize(32, 32, 6, 3)).toEqual({ width: 96, height: 64, rows: 2 })
    expect(sheetSize(16, 24, 5, 2, 2, 1)).toEqual({
      width: 2 * 2 + 2 * 16 + 1,
      height: 4 + 3 * 24 + 2 * 1,
      rows: 3,
    })
  })

  it('places frames row-major inside margin and spacing', () => {
    const info = sheetInfoFor(8, 6, 5, 3, 10, true, 1, 1)
    expect(info.rows).toBe(2)
    expect(frameOrigin(info, 0)).toEqual({ x: 1, y: 1 })
    expect(frameOrigin(info, 3)).toEqual({ x: 1, y: 1 + 6 + 1 })
    expect(frameOrigin(info, 4)).toEqual({ x: 1 + 8 + 1, y: 1 + 6 + 1 })
  })

  it('packs frames exactly, gaps included', () => {
    const first = createImage(2, 2)
    setPixel(first, 1, 0, RED)
    const second = createImage(2, 2)
    setPixel(second, 0, 1, BLUE)

    const sheet = composeSheet([first, second], 2, 1, 1)
    expect(sheet).not.toBeNull()
    expect(sheet!.width).toBe(1 + 2 + 1 + 2 + 1)
    expect(sheet!.height).toBe(1 + 2 + 1)
    expect(pixelAt(sheet!, 2, 1)).toEqual(RED)
    expect(pixelAt(sheet!, 4, 2)).toEqual(BLUE)
    // 帧之间 1px 的间隙保持为空。
    expect(pixelAt(sheet!, 3, 1).a).toBe(0)
  })

  it('returns null for an empty frame list', () => {
    expect(composeSheet([], 4)).toBeNull()
  })
})