import { describe, expect, it } from 'vitest'
import type { AssetType, StyleGuide } from '../domain/types'
import { ASSET_STYLES, applyAssetStyle } from './assetStyles'
import { composeHD2DDraft, DEFAULT_CHARACTER_PROMPT } from './hd2dComposition'

const guide = applyAssetStyle({} as StyleGuide, ASSET_STYLES.find((style) => style.id === 'hd2d')!)

describe('HD2D single asset composition', () => {
  it.each([
    ['sprite', /full body.*feet/i], ['prop', /single prop/i], ['building', /complete roof/i],
  ] as [AssetType, RegExp][])('frames %s once and leaves the draft untouched', (assetType, expected) => {
    const input = { prompt: 'a small subject', assetType, guide }
    const result = composeHD2DDraft(input)
    expect(result).toMatch(expected)
    expect(result).toMatch(/margin/i)
    expect(composeHD2DDraft({ ...input, prompt: result })).toBe(result)
    expect(input.prompt).toBe('a small subject')
  })
  it.each([
    { mapIntent: true }, { atlas: true }, { inpaint: true },
    { prompt: 'hero sprite sheet, 4 frames' }, { prompt: '角色图集，4 列 × 2 行' },
    { prompt: '道具组合（木箱、木桶）' }, { assetType: 'tile' as const },
    { guide: undefined }, { guide: { ...guide, styleId: 'unknown' } }, { guide: { ...guide, stylePrompt: '' } },
  ])('does not force single asset framing outside ordinary explicit HD2D: %j', (override) => {
    const input = { prompt: 'a small subject', assetType: 'sprite' as AssetType, guide, ...override }
    expect(composeHD2DDraft(input)).toBe(input.prompt)
  })
  it('only neutralizes the recognizable unedited default front pose, never handwritten views', () => {
    const result = composeHD2DDraft({ prompt: DEFAULT_CHARACTER_PROMPT, assetType: 'sprite', guide })
    expect(result).not.toContain('正面站姿')
    expect(composeHD2DDraft({ prompt: `${DEFAULT_CHARACTER_PROMPT}，保留我写的侧视`, assetType: 'sprite', guide })).toContain('正面站姿')
    expect(composeHD2DDraft({ prompt: 'front view, looking right', assetType: 'sprite', guide })).toContain('front view, looking right')
    expect(composeHD2DDraft({ prompt: DEFAULT_CHARACTER_PROMPT, assetType: 'sprite', guide: { ...guide, perspective: 'front' } })).toContain('正面站姿')
  })
})
