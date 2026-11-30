/**
 * mock 图像：为生成素材、缩略图、
 * 后处理预览与 AI 任务结果提供确定性的 SVG 替代图。
 */
import type { AIJob, AIJobImage, Asset, PostProcessOptions } from '../../domain/types'
import { uniq } from '../../lib/utils'
import type { MockProjectRecord } from './model'
import { hashString } from './model'
import { PALETTE_COLORS } from './demo'

/** 按任务 ID 索引的扩绘预览；携带的是 data URL，而非文件。 */
export const mockInpaint = new Map<string, { url: string; width: number; height: number }>()

export const TYPE_TINT: Record<string, { base: string; light: string; dark: string }> = {
  tile: { base: '#4f8f4a', light: '#8ccf6f', dark: '#2f4b5e' },
  building: { base: '#b85c38', light: '#e8c07a', dark: '#2f4b5e' },
  sprite: { base: '#3e6b5a', light: '#6ec6e8', dark: '#0f1b2a' },
  prop: { base: '#d98f4a', light: '#f2e6c9', dark: '#b85c38' },
  ui: { base: '#6fae5f', light: '#f2b84b', dark: '#1e2f45' },
  fx: { base: '#c94f4f', light: '#f2b84b', dark: '#0f1b2a' },
  other: { base: '#5f6d7e', light: '#8b99ab', dark: '#1d2835' },
}

/** 直接从 PNG data URL 的头部读取宽高。 */
export function pngSize(dataURL: string): { w: number; h: number } | null {
  const comma = dataURL.indexOf(',')
  if (comma < 0) return null
  try {
    const binary = atob(dataURL.slice(comma + 1))
    if (binary.length < 24) return null
    const bytes = new Uint8Array(binary.length)
    for (let i = 0; i < binary.length; i += 1) bytes[i] = binary.charCodeAt(i)
    if (bytes[0] !== 0x89 || bytes[1] !== 0x50 || bytes[2] !== 0x4e || bytes[3] !== 0x47) return null
    const w = ((bytes[16] << 24) | (bytes[17] << 16) | (bytes[18] << 8) | bytes[19]) >>> 0
    const h = ((bytes[20] << 24) | (bytes[21] << 16) | (bytes[22] << 8) | bytes[23]) >>> 0
    if (!w || !h || w > 16384 || h > 16384) return null
    return { w, h }
  } catch {
    return null
  }
}

/** 尺寸与一帧动画相当的透明 SVG（仅浏览器 mock 使用）。 */
export function blankFrame(width: number, height: number): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${Math.max(1, width)}" height="${Math.max(1, height)}"/>`
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
}

export function assetThumb(asset: Pick<Asset, 'id' | 'type'>): string {
  const tint = TYPE_TINT[asset.type] ?? TYPE_TINT.other
  let state = hashString(asset.id) || 1
  const next = () => {
    state = (state * 1664525 + 1013904223) >>> 0
    return state
  }
  const blocks: string[] = []
  for (let i = 0; i < 22; i += 1) {
    const x = (next() % 15) * 4
    const y = (next() % 15) * 4
    const color = next() % 3 === 0 ? tint.light : next() % 3 === 0 ? tint.dark : tint.base
    blocks.push(`<rect x="${x}" y="${y}" width="4" height="4" fill="${color}"/>`)
  }
  const svg = [
    '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64" shape-rendering="crispEdges">',
    `<rect width="64" height="64" fill="${tint.base}"/>`,
    ...blocks,
    `<rect y="56" width="64" height="8" fill="${tint.dark}" opacity="0.45"/>`,
    `<rect width="64" height="64" fill="none" stroke="${tint.dark}" stroke-width="2"/>`,
    '</svg>',
  ].join('')
  return `data:image/svg+xml;utf8,${encodeURIComponent(svg)}`
}

export function clampInt(value: number, min: number, max: number): number {
  if (!Number.isFinite(value)) return min
  return Math.min(max, Math.max(min, Math.round(value)))
}

/** 小型确定性伪随机数生成器，让 mock 预览在相同种子下逐次一致。 */
export function seededRandom(seed: number): () => number {
  let state = (Math.trunc(seed) >>> 0) || 1
  return () => {
    state = (Math.imul(state, 1664525) + 1013904223) >>> 0
    return state / 4294967296
  }
}

/* ------------------------------------------------ 像素完美（mock） */

/**
 * 浏览器没有画布就无法解码栅格像素，因此 mock 镜像了
 * Go 端的几何与色板规则，但预览时沿用已有的缩略图。
 * 界面会把这些结果标注为模拟。
 */
export function postProcessTargetSize(
  asset: Asset,
  options: PostProcessOptions,
): { w: number; h: number } {
  const sourceW = Math.max(1, asset.dimensions.w)
  const sourceH = Math.max(1, asset.dimensions.h)
  let w = Math.round(options.width)
  let h = Math.round(options.height)
  if (!Number.isFinite(w) || w <= 0) w = 0
  if (!Number.isFinite(h) || h <= 0) h = 0
  if (w === 0 && h === 0) {
    w = sourceW
    h = sourceH
  } else if (h === 0) {
    h = Math.max(1, Math.round((sourceH * w) / sourceW))
  } else if (w === 0) {
    w = Math.max(1, Math.round((sourceW * h) / sourceH))
  }
  return {
    w: Math.min(2048, Math.max(1, w)),
    h: Math.min(2048, Math.max(1, h)),
  }
}

/** 浏览器没有像素，因此评审数据镜像色板。 */
export function mockPixelStats(width: number, height: number, colors: string[]) {
  const lums = colors.map((hex) => lumaOfHex(hex)).filter((value) => Number.isFinite(value))
  return {
    width,
    height,
    colors: colors.length,
    opaque: width * height,
    semiAlpha: 0,
    deadBlackPct: 0,
    minLum: lums.length > 0 ? Math.round(Math.min(...lums) * 10) / 10 : 0,
    maxLum: lums.length > 0 ? Math.round(Math.max(...lums) * 10) / 10 : 0,
  }
}

export function lumaOfHex(hex: string): number {
  const value = hex.replace('#', '')
  if (value.length !== 6) return Number.NaN
  const r = parseInt(value.slice(0, 2), 16)
  const g = parseInt(value.slice(2, 4), 16)
  const b = parseInt(value.slice(4, 6), 16)
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

export function postProcessColors(
  record: MockProjectRecord,
  asset: Asset,
  options: PostProcessOptions,
): string[] {
  if (options.colors.length > 0) return uniq(options.colors.filter(Boolean))
  const palette = record.palettes.find((item) => item.id === asset.paletteId)
  const max = Math.min(64, Math.max(2, Math.round(options.maxColors) || 16))
  return (palette?.colors ?? []).slice(0, max)
}

/* ------------------------------------------------------------- AI 草稿 */

/** 生成图像的浏览器替身：确定性的像素块。 */
export function aiImageSVG(job: AIJob, index: number): string {
  const width = Math.min(512, Math.max(64, job.width))
  const height = Math.min(512, Math.max(64, job.height))
  const rand = seededRandom(hashString(`${job.id}:${index}`) || 1)
  const parts: string[] = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" shape-rendering="crispEdges">`,
    `<rect width="${width}" height="${height}" fill="#1b2431"/>`,
  ]
  const cells = 16
  const size = Math.max(4, Math.trunc(width / cells))
  for (let y = 0; y < cells; y += 1) {
    for (let x = 0; x < cells; x += 1) {
      if (rand() < 0.45) continue
      const color = PALETTE_COLORS[Math.trunc(rand() * PALETTE_COLORS.length)] ?? '#4f8f4a'
      parts.push(`<rect x="${x * size}" y="${y * size}" width="${size}" height="${size}" fill="${color}" opacity="0.85"/>`)
    }
  }
  parts.push('</svg>')
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(parts.join(''))}`
}

export function aiInpaintSVG(base: string, width: number, height: number, seedText: string): string {
  const w = Math.max(1, Math.min(2048, Math.trunc(width)))
  const h = Math.max(1, Math.min(2048, Math.trunc(height)))
  const rand = seededRandom(hashString(seedText) || 1)
  const dx = 2 + Math.trunc(rand() * Math.max(2, w / 40))
  const dy = 1 + Math.trunc(rand() * Math.max(1, h / 40))
  const parts = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" shape-rendering="crispEdges">`,
    `<image href="${base}" width="${w}" height="${h}" preserveAspectRatio="none"/>`,
    `<image href="${base}" width="${w}" height="${h}" preserveAspectRatio="none" transform="translate(${dx} ${dy})" opacity="0.7"/>`,
    '</svg>',
  ]
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(parts.join(''))}`
}

export function aiJobImages(job: AIJob): AIJobImage[] {
  if (job.mode === 'inpaint') {
    const entry = mockInpaint.get(job.id)
    if (entry) {
      return [
        {
          index: 0,
          file: 'inpaint-1.svg',
          url: entry.url,
          width: entry.width,
          height: entry.height,
        },
      ]
    }
  }
  return Array.from({ length: job.count }, (_, index) => ({
    index,
    file: `mock-${index}.svg`,
    url: aiImageSVG(job, index),
    width: Math.min(512, Math.max(64, job.width)),
    height: Math.min(512, Math.max(64, job.height)),
  }))
}

/* --------------------------------------------------------------- 平台 */
