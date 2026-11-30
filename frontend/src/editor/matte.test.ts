import { describe, expect, it } from 'vitest'
import { borderPalette, keyColors, matteHex, parseMatteColor } from './matte'
import { createImage, pixelAt, setPixel } from './pixels'

const bg = { r: 250, g: 250, b: 245 }
const art = { r: 40, g: 120, b: 60 }

/** 一张 6×6 的图像：背景帧、一个艺术像素，以及第二个背景区域。 */
function sticker() {
  const image = createImage(6, 6)
  for (let y = 0; y < 6; y += 1) {
    for (let x = 0; x < 6; x += 1) {
      setPixel(image, x, y, { ...bg, a: 255 })
    }
  }
  setPixel(image, 3, 3, { ...art, a: 255 })
  return image
}

describe('parseMatteColor', () => {
  it('reads #rrggbb and rejects anything else', () => {
    expect(parseMatteColor('#3c8fd0')).toEqual({ r: 0x3c, g: 0x8f, b: 0xd0 })
    expect(parseMatteColor('ffff')).toBeNull()
    expect(matteHex({ r: 0x3c, g: 0x8f, b: 0xd0 })).toBe('#3c8fd0')
  })
})

describe('keyColors', () => {
  it('clears the background connected to the canvas edge', () => {
    const image = sticker()
    const cleared = keyColors(image, { colors: [bg], tolerance: 8, contiguous: true })
    expect(cleared).toBe(35)
    expect(pixelAt(image, 0, 0).a).toBe(0)
    expect(pixelAt(image, 3, 3)).toEqual({ ...art, a: 255 })
  })

  it('leaves an enclosed pocket alone unless every match is cleared', () => {
    const image = sticker()
    // 重新打开该区域：在其周围画一圈艺术像素，使其不与边缘连通。
    for (let i = 1; i < 5; i += 1) {
      setPixel(image, i, 1, { ...art, a: 255 })
      setPixel(image, i, 4, { ...art, a: 255 })
      setPixel(image, 1, i, { ...art, a: 255 })
      setPixel(image, 4, i, { ...art, a: 255 })
    }
    keyColors(image, { colors: [bg], tolerance: 8, contiguous: true })
    // (2,2) 位于这圈像素之内，因此泛洪从未到达它。
    expect(pixelAt(image, 2, 2).a).toBe(255)
  })

  it('clears every match when not contiguous', () => {
    const image = sticker()
    keyColors(image, { colors: [bg], tolerance: 8, contiguous: true })
    const second = sticker()
    const cleared = keyColors(second, { colors: [bg], tolerance: 8, contiguous: false })
    expect(cleared).toBe(35)
  })

  it('keeps colours outside the tolerance', () => {
    const image = sticker()
    setPixel(image, 0, 0, { r: 0, g: 0, b: 0, a: 255 })
    const cleared = keyColors(image, { colors: [bg], tolerance: 4, contiguous: true })
    expect(cleared).toBe(34)
    expect(pixelAt(image, 0, 0).a).toBe(255)
  })
})

describe('borderPalette', () => {
  it('reads the frame colour off the canvas border', () => {
    const palette = borderPalette(sticker(), 4)
    expect(palette[0]).toEqual(bg)
  })
})