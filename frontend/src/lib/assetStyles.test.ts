import { describe, expect, it } from 'vitest'
import { ASSET_STYLES, applyAssetStyle, clearAssetStyle, styleIdForGuide } from './assetStyles'
import type { StyleGuide } from '../domain/types'

const hd2d = ASSET_STYLES.find((style) => style.id === 'hd2d')!
const legacy: StyleGuide = {
  perspective: '3/4-topdown-orthographic', outline: 'none', light: 'top-left', maxColors: 40,
  stylePrompt: 'high-resolution pixel art: denser pixel grid, fine value layering, clean subject edges, ready for 3d scene lighting',
  negativePrompt: 'blurry, anti-aliasing, smooth gradients, photorealistic, text, watermark, extra limbs, over-sharpened, noisy',
}

describe('explicit style identity', () => {
  it('sets identity on selection and preserves edited color, view and outline values', () => {
    const guide = applyAssetStyle(legacy, hd2d)
    expect(guide.styleId).toBe('hd2d')
    expect(styleIdForGuide({ ...guide, maxColors: 52, outline: '1px-dark', perspective: 'side' })).toBe('hd2d')
  })
  it('recognizes only the complete six-field legacy HD2D fingerprint without an id', () => {
    expect(styleIdForGuide(legacy)).toBe('hd2d')
    for (const field of Object.keys(legacy) as (keyof StyleGuide)[]) {
      expect(styleIdForGuide({ ...legacy, [field]: field === 'maxColors' ? 39 : 'changed' }), field).toBeNull()
      const incomplete = { ...legacy }; delete incomplete[field]
      expect(styleIdForGuide(incomplete as StyleGuide), field).toBeNull()
    }
    expect(styleIdForGuide({ ...legacy, ...hd2d.guide })).toBeNull()
  })
  it('never activates empty prompts or unknown identities, even with the legacy fingerprint', () => {
    expect(styleIdForGuide({ ...legacy, styleId: 'future-style' })).toBeNull()
    expect(styleIdForGuide({ ...legacy, styleId: 'hd2d', stylePrompt: '  ' })).toBeNull()
  })
  it('clears identity and anchors without resetting editor metadata', () => {
    const cleared = clearAssetStyle({ ...legacy, styleId: 'hd2d' })
    expect(cleared).not.toHaveProperty('styleId')
    expect(cleared).toMatchObject({ perspective: legacy.perspective, maxColors: 40, outline: 'none', stylePrompt: '', negativePrompt: '' })
    expect(styleIdForGuide(cleared)).toBeNull()
  })
  it('uses compact material/cluster guidance without hardcoded view or lighting', () => {
    expect(hd2d.guide.stylePrompt).toMatch(/pixel clusters/)
    expect(hd2d.guide.stylePrompt).toMatch(/material/)
    expect(hd2d.guide.stylePrompt).toMatch(/silhouette/)
    expect(hd2d.guide.stylePrompt).not.toMatch(/top.down|upper left|3d scene|fine value layering/)
  })
})

const OUTLINES = ['1px-dark', '1px-colored', 'none']
const LIGHTS = ['top-left', 'top-right', 'top']
const PERSPECTIVES = ['3/4-topdown-orthographic', 'top-down', 'side-view']

describe('asset style templates', () => {
  it('uses unique ids and names', () => {
    const ids = ASSET_STYLES.map((style) => style.id)
    const names = ASSET_STYLES.map((style) => style.name)
    expect(new Set(ids).size).toBe(ids.length)
    expect(new Set(names).size).toBe(names.length)
  })

  it('only writes values the style guide accepts', () => {
    for (const style of ASSET_STYLES) {
      expect(OUTLINES, style.id).toContain(style.guide.outline)
      expect(LIGHTS, style.id).toContain(style.guide.light)
      if (style.guide.perspective) {
        expect(PERSPECTIVES, style.id).toContain(style.guide.perspective)
      }
      expect(Number.isInteger(style.guide.maxColors), style.id).toBe(true)
      expect(style.guide.maxColors, style.id).toBeGreaterThanOrEqual(2)
      expect(style.guide.maxColors, style.id).toBeLessThanOrEqual(64)
    }
  })

  it('carries its own prompt instead of copying another style', () => {
    const prompts = ASSET_STYLES.map((style) => style.guide.stylePrompt)
    expect(new Set(prompts).size).toBe(prompts.length)
    for (const style of ASSET_STYLES) {
      expect(style.guide.stylePrompt.trim().length, style.id).toBeGreaterThan(10)
      expect(style.guide.negativePrompt, style.id).toContain('text')
      expect(style.summary.trim().length, style.id).toBeGreaterThan(4)
      expect(style.traits.length, style.id).toBeGreaterThanOrEqual(2)
      expect(style.references.length, style.id).toBeGreaterThanOrEqual(1)
      expect(style.tips.trim().length, style.id).toBeGreaterThan(10)
    }
  })
})
