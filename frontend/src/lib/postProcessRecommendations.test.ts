import { describe, expect, it } from 'vitest'
import type { StyleGuide } from '../domain/types'
import { ASSET_STYLES, applyAssetStyle } from './assetStyles'
import { postProcessRecommendation, postProcessDraftKey } from './postProcessRecommendations'

const guide = applyAssetStyle({} as StyleGuide, ASSET_STYLES.find((style) => style.id === 'hd2d')!)
const colors = ['#eeeeee', '#112233', '#334455']

describe('post process recommendations', () => {
  it('starts HD2D at auto 40 colors with no outline, cleanup, trim or dithering even with a project palette', () => {
    expect(postProcessRecommendation('sprite', colors, guide)).toMatchObject({
      hd2d: true, paletteMode: 'auto', gridMode: 'auto', options: { maxColors: 40, colors, outline: false, cleanup: false, trim: false, dither: 'none' },
    })
  })
  it.each([[1, 2], [53, 53], [99, 64]])('uses current color limit %s clamped to %s', (maxColors, expected) => {
    expect(postProcessRecommendation('prop', [], { ...guide, maxColors }).options.maxColors).toBe(expected)
  })
  it('honors current dark outline, but never silently substitutes dark for tinted', () => {
    expect(postProcessRecommendation('prop', colors, { ...guide, outline: '1px-dark' }).options.outline).toBe(true)
    for (const outline of ['tinted', '1px-colored']) {
      const result = postProcessRecommendation('sprite', colors, { ...guide, outline })
      expect(result.options.outline).toBe(false)
      expect(result.warning).toContain('同色系描边模式不受像素化工具支持')
    }
  })
  it('preserves ordinary defaults and does not enable HD2D for stale ids or empty anchors', () => {
    for (const style of [undefined, { ...guide, stylePrompt: '' }, { ...guide, styleId: 'unknown' }]) {
      expect(postProcessRecommendation('building', colors, style)).toMatchObject({ hd2d: false, paletteMode: 'palette', options: { maxColors: 3, cleanup: true, outline: true, trim: false, colors, outlineColor: '#112233' } })
      expect(postProcessRecommendation('tile', [], style)).toMatchObject({ paletteMode: 'auto', options: { maxColors: 16, cleanup: true, outline: false, checkSeam: true } })
    }
  })
  it('isolates draft keys by project path/id, asset, version and source', () => {
    const base = { projectPath: '/a', projectId: 'project', assetId: 'asset', version: 'v1', source: 'current' as const }
    const keys = [base, { ...base, projectPath: '/b' }, { ...base, projectId: 'other' }, { ...base, assetId: 'other' }, { ...base, version: 'v2' }, { ...base, source: 'native' as const }].map(postProcessDraftKey)
    expect(new Set(keys).size).toBe(keys.length)
  })
})
