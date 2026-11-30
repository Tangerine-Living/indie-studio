import type { AssetType, PostProcessOptions, PostProcessSource, StyleGuide } from '../domain/types'
import { styleIdForGuide } from './assetStyles'

const POST_COLORS = ['#111821', '#f2f6fa', '#e8c07a', '#b85c38', '#4f8f4a', '#6ec6e8']
function darkestColor(colors: string[]): string | null {
  let best: string | null = null
  let luminance = Infinity
  for (const color of colors) {
    const hex = color.replace('#', '')
    if (hex.length !== 6) continue
    const r = Number.parseInt(hex.slice(0, 2), 16) / 255
    const g = Number.parseInt(hex.slice(2, 4), 16) / 255
    const b = Number.parseInt(hex.slice(4, 6), 16) / 255
    const value = 0.2126 * r + 0.7152 * g + 0.0722 * b
    if (value < luminance) { luminance = value; best = color.startsWith('#') ? color : `#${color}` }
  }
  return best
}

export interface PostProcessRecommendation {
  hd2d: boolean
  paletteMode: 'palette' | 'auto'
  gridMode: 'auto'
  options: Pick<PostProcessOptions, 'trim' | 'alphaThreshold' | 'maxColors' | 'colors' | 'dither' | 'ditherStrength' | 'cleanup' | 'outline' | 'outlineColor' | 'checkSeam'>
  warning: string
}

export function postProcessRecommendation(type: AssetType, paletteColors: string[], guide?: StyleGuide | null): PostProcessRecommendation {
  const hd2d = styleIdForGuide(guide) === 'hd2d'
  const hasPalette = paletteColors.length > 0
  const tintedUnsupported = hd2d && ['tinted', '1px-colored'].includes(guide?.outline ?? '')
  return {
    hd2d,
    paletteMode: hd2d ? 'auto' : hasPalette ? 'palette' : 'auto',
    gridMode: 'auto',
    options: {
      trim: false,
      alphaThreshold: 128,
      maxColors: hd2d ? Math.min(64, Math.max(2, guide!.maxColors)) : hasPalette ? Math.min(16, paletteColors.length) : 16,
      colors: hasPalette ? [...paletteColors] : [...POST_COLORS],
      dither: 'none',
      ditherStrength: 0.8,
      cleanup: !hd2d,
      outline: hd2d ? guide!.outline === '1px-dark' : type === 'sprite' || type === 'building',
      outlineColor: darkestColor(paletteColors) ?? '#0c1016',
      checkSeam: type === 'tile',
    },
    warning: hd2d
      ? [
          hasPalette ? '项目调色板仍可手选；HD-2D 推荐自动取色，固定调色板可能限制明暗与材质层次。' : 'HD-2D 推荐自动取色以保留有限明暗与材质层次。',
          tintedUnsupported ? '当前同色系描边模式不受像素化工具支持；推荐关闭描边，不会自动替换成深色描边。' : '',
        ].filter(Boolean).join(' ')
      : '',
  }
}

export interface PostProcessDraftIdentity {
  projectPath?: string
  projectId?: string
  assetId: string
  version: string
  source: PostProcessSource
}
export function postProcessDraftKey(identity: PostProcessDraftIdentity): string {
  return `assets:post:${JSON.stringify(identity)}`
}
