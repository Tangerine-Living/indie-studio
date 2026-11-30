import { describe, expect, it } from 'vitest'
import { cutCell, detectCells, evenCells, packAtlas } from './slice'
import { createImage, pixelAt, setPixel } from './pixels'
import type { PixelImage } from './pixels'

/** 一个单元格：两列透明、2px 外框，随后是蓝色艺术。 */
function raggedCell(): PixelImage {
  const image = createImage(24, 24)
  for (let y = 0; y < 24; y += 1) {
    for (let x = 0; x < 24; x += 1) {
      if (x < 2) continue
      const frame = x < 4 || y < 2 || y > 21
      setPixel(image, x, y, frame ? { r: 50, g: 52, b: 34, a: 255 } : { r: 30, g: 110, b: 190, a: 255 })
    }
  }
  return image
}

describe('cutCell', () => {
  it('counts the inset from the first opaque line, not from the bbox', () => {
    const cell = { x: 0, y: 0, w: 24, h: 24 }
    // 两列透明被裁掉，随后 2px 外框内缩，因此
    // 结果的第一个像素是艺术像素。
    const cut = cutCell(raggedCell(), cell, 2, 8)
    const corner = pixelAt(cut, 0, 0)
    expect(corner.b).toBeGreaterThan(corner.r + 30)
  })

  it('keeps frames when a smaller inset is asked for', () => {
    const cut = cutCell(raggedCell(), { x: 0, y: 0, w: 24, h: 24 }, 0, 8)
    const corner = pixelAt(cut, 0, 0)
    expect(corner.r).toBeGreaterThan(corner.b)
  })
})

describe('evenCells', () => {
  it('excludes margin and gutter', () => {
    const cells = evenCells(40, 20, 2, 1, 2, 4)
    expect(cells).toEqual([
      { x: 2, y: 2, w: 16, h: 16 },
      { x: 22, y: 2, w: 16, h: 16 },
    ])
  })
})

describe('packAtlas', () => {
  it('lays frames out left to right, top to bottom', () => {
    const red = createImage(4, 4)
    for (let y = 0; y < 4; y += 1) for (let x = 0; x < 4; x += 1) setPixel(red, x, y, { r: 200, g: 0, b: 0, a: 255 })
    const blue = createImage(4, 4)
    for (let y = 0; y < 4; y += 1) for (let x = 0; x < 4; x += 1) setPixel(blue, x, y, { r: 0, g: 0, b: 200, a: 255 })
    const atlas = packAtlas([red, blue, red, blue], 2, 4)
    expect(atlas.width).toBe(8)
    expect(atlas.height).toBe(8)
    expect(pixelAt(atlas, 0, 0).r).toBe(200)
    expect(pixelAt(atlas, 6, 0).b).toBe(200)
    // 第三帧位于第二行：又是红色，而非蓝色那一帧。
    expect(pixelAt(atlas, 2, 6).r).toBe(200)
    expect(pixelAt(atlas, 6, 6).b).toBe(200)
  })
})

describe('detectCells', () => {
  /** 2×2 个 28px 单元格，含 4px 外边距与间隙，每个都以橄榄色描边。 */
  function sheet(): PixelImage {
    const image = createImage(68, 68)
    const interior = [
      { r: 90, g: 150, b: 60, a: 255 },
      { r: 40, g: 100, b: 180, a: 255 },
      { r: 170, g: 120, b: 70, a: 255 },
      { r: 150, g: 150, b: 150, a: 255 },
    ]
    for (let row = 0; row < 2; row += 1) {
      for (let column = 0; column < 2; column += 1) {
        const x0 = 4 + column * 32
        const y0 = 4 + row * 32
        for (let y = 0; y < 28; y += 1) {
          for (let x = 0; x < 28; x += 1) {
            const frame = x < 2 || y < 2 || x > 25 || y > 25
            setPixel(image, x0 + x, y0 + y, frame ? { r: 50, g: 52, b: 34, a: 255 } : interior[row * 2 + column])
          }
        }
      }
    }
    return image
  }

  it('finds the cells, the gutter and the frame inset', () => {
    const grid = detectCells(sheet())
    expect(grid).not.toBeNull()
    expect(grid!.columns).toBe(2)
    expect(grid!.rows).toBe(2)
    expect(grid!.cells.length).toBe(4)
    expect(grid!.gutter).toBe(4)
    expect(grid!.inset).toBe(2)
    expect(grid!.cells[0]).toEqual({ x: 4, y: 4, w: 28, h: 28 })
  })

  it('returns null when there is nothing to find', () => {
    expect(detectCells(createImage(8, 8))).toBeNull()
  })
})

describe('detectCells on a full-bleed picture', () => {
  /** 每个像素都与其相邻像素不同：是绘制好的地图，而非图集。 */
  function denseMap(): PixelImage {
    const image = createImage(96, 96)
    for (let y = 0; y < 96; y += 1) {
      for (let x = 0; x < 96; x += 1) {
        setPixel(image, x, y, {
          r: (x * 7) % 256,
          g: (y * 5) % 256,
          b: ((x + y) * 3) % 256,
          a: 255,
        })
      }
    }
    return image
  }

  it('reports no grid instead of one giant cell', () => {
    expect(detectCells(denseMap())).toBeNull()
  })
})
