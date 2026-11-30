/**
 * 面向素材、导出、选择器与应用设置的 mock 平台方法。基于共享上下文的普通函数，
 * 由 createMockPlatform 组合而成。
 */
import type { Platform } from '../types'
import type { MockContext } from './context'
import { AppError } from '../../lib/errors'
import type { Asset, AssetType, ImportSummary, PostProcessOptions, PostProcessPreview } from '../../domain/types'
import { ASSET_TYPES } from '../../domain/types'
import { clone, currentRecord, hashString, mockExportFolder, requireRecord } from './model'
import type { MockProjectRecord } from './model'
import { assetThumb, blankFrame, mockPixelStats, pngSize, postProcessColors, postProcessTargetSize } from './media'
import { newID, nowISO } from '../../lib/utils'
import { sheetSize } from '../../editor/sheet'

/** 与后端 normalize 保持一致：缺失时回退默认值，越界夹到 0..50。 */
function clampStitchPercent(value: number | undefined, fallback: number): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) return fallback
  return Math.min(50, Math.max(0, Math.round(value)))
}

/** 浏览器只模拟来源/乐观锁契约，不声称执行真实像素算法。 */
function postProcessInput(record: MockProjectRecord, asset: Asset, options: PostProcessOptions) {
  const source = options.source ?? 'current'
  const native = !asset.animation ? record.nativeSources?.[asset.id] : undefined
  if (source === 'native' && !native) throw new AppError('NATIVE_SOURCE_NOT_FOUND', '没有可用的生成原图')
  const url = source === 'native' ? native!.url : record.thumbs?.[asset.id] ?? assetThumb(asset)
  const sourceHash = source === 'native' ? native!.hash : asset.versions.find((item) => item.id === asset.currentVersion)?.hash ?? asset.sourceHash ?? `mock-current:${hashString(url)}`
  const inputVersion = asset.currentVersion ?? ''
  if (options.expectedVersion !== undefined && options.expectedVersion !== inputVersion) {
    throw new AppError('VERSION_CONFLICT', '素材版本已变化，请重新预览')
  }
  if (options.expectedSourceHash !== undefined && options.expectedSourceHash !== sourceHash) {
    throw new AppError('SOURCE_CONFLICT', '处理来源已变化，请重新预览')
  }
  const width = source === 'native' ? native!.width : asset.dimensions.w
  const height = source === 'native' ? native!.height : asset.dimensions.h
  return { source, url, sourceHash, inputVersion, width, height }
}

export function assetMethods(ctx: MockContext): Partial<Platform> {
  return {
    async listAssets() {
      const record = currentRecord(ctx.db)
      if (!record) return []
      return clone(
        [...record.assets].sort(
          (a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
        ),
      )
    },

    async saveAsset(asset) {
      const record = requireRecord(ctx.db)
      const index = record.assets.findIndex((item) => item.id === asset.id)
      if (index < 0) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', asset.id)
      const name = asset.name.trim()
      if (!name) throw new AppError('INVALID_ASSET', '素材名称不能为空')
      const next: Asset = { ...clone(asset), name, updatedAt: nowISO() }
      record.assets[index] = next
      ctx.commit()
      return clone(next)
    },

    async deleteAsset(id) {
      const record = requireRecord(ctx.db)
      const index = record.assets.findIndex((item) => item.id === id)
      if (index < 0) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', id)
      record.assets.splice(index, 1)
      if (record.thumbs) delete record.thumbs[id]
      ctx.commit()
    },

    async importAssets(paths, type) {
      const record = requireRecord(ctx.db)
      const summary: ImportSummary = { imported: [], duplicates: [], failed: [] }
      const now = nowISO()
      for (const raw of paths) {
        const path = raw.trim()
        if (!path) continue
        if (!/\.(png|jpe?g|gif|webp|bmp)$/i.test(path)) {
          summary.failed.push({ path, message: '不支持的格式（支持 PNG / JPEG / GIF / WebP / BMP）' })
          continue
        }
        const hash = `mock:${path.toLowerCase()}`
        const existing = record.assets.find((asset) => asset.sourceHash === hash)
        if (existing) {
          summary.duplicates.push({ path, assetId: existing.id, name: existing.name })
          continue
        }
        const base = path.replace(/\\/g, '/').split('/').pop() ?? ''
        const name = base.replace(/\.[^.]+$/, '').trim() || '未命名素材'
        const seed = hashString(path)
        const w = 16 + (seed % 5) * 8
        const h = 16 + ((seed >>> 3) % 5) * 8
        const asset: Asset = {
          schemaVersion: 1,
          id: newID(),
          name,
          type: type as AssetType,
          tags: ['导入'],
          status: 'draft',
          dimensions: { w, h },
          pivot: { x: w / 2, y: h - 1 },
          paletteId: record.session.project.settings.defaultPaletteId,
          questIds: [],
          license: 'imported',
          source: { kind: 'imported' },
          sourceHash: hash,
          versions: [],
          createdAt: now,
          updatedAt: now,
        }
        record.assets.push(asset)
        summary.imported.push(clone(asset))
      }
      ctx.commit()
      return clone(summary)
    },

    async createBlankAsset(input) {
      const record = requireRecord(ctx.db)
      const name = input.name.trim()
      if (!name) throw new AppError('INVALID_ASSET', '素材名称不能为空')
      if (name.length > 80) throw new AppError('INVALID_ASSET', '素材名称不能超过 80 个字符')
      if (!ASSET_TYPES.includes(input.type)) {
        throw new AppError('INVALID_ASSET', '素材类型不合法', input.type)
      }
      const width = Math.round(Number(input.width) || 0)
      const height = Math.round(Number(input.height) || 0)
      if (width < 1 || height < 1 || width > 2048 || height > 2048) {
        throw new AppError('INVALID_ASSET', '画布尺寸需在 1–2048 像素之间')
      }
      const now = nowISO()
      const asset: Asset = {
        schemaVersion: 1,
        id: newID(),
        name,
        type: input.type,
        tags: [],
        status: 'draft',
        dimensions: { w: width, h: height },
        pivot: { x: width / 2, y: height - 1 },
        paletteId: input.paletteId || record.session.project.settings.defaultPaletteId,
        questIds: [],
        license: 'original',
        source: { kind: 'blank' },
        sourceHash: '',
        versions: [],
        createdAt: now,
        updatedAt: now,
      }
      record.assets.push(asset)
      ctx.commit()
      return clone(asset)
    },

    async pickImageFiles() {
      const answer = await ctx.promptPath(
        '输入图片路径（多个用 ; 分隔）',
        'C:\\PixelBench\\导入\\新素材.png',
      )
      if (!answer) return []
      return answer
        .split(/[;\n]/)
        .map((item) => item.trim())
        .filter(Boolean)
    },

    async pickDirectory(title = '选择文件夹') {
      return ctx.promptPath(title, 'C:\\PixelBench')
    },

    async pickProjectFile() {
      return ctx.promptPath('打开 Indie Studio 项目（输入 project.json 路径）', 'C:\\PixelBench\\示例项目\\小镇广场\\project.json')
    },

    async openProjectFolder() {
      /* 浏览器预览没有资源管理器；有意不执行任何操作 */
    },

    async openTrashFolder() {
      /* 浏览器预览没有资源管理器；有意不执行任何操作 */
    },

    async openLogsFolder() {
      /* 浏览器预览没有日志目录；有意不执行任何操作 */
    },

    async assetURL(assetId) {
      const record = currentRecord(ctx.db)
      const asset = record?.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      return record?.thumbs?.[assetId] ?? assetThumb(asset)
    },

    async assetSource(assetId) {
      const record = currentRecord(ctx.db)
      const asset = record?.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const animation = asset.animation
      if (animation?.frameWidth && animation?.frameHeight) {
        // 浏览器 mock 没有画布，无法裁剪 PNG 字节；改为重新打开
        // 尺寸正确的空白帧，而不是整张图集。
        return {
          file: 'frames/000.png',
          url: blankFrame(animation.frameWidth, animation.frameHeight),
        }
      }
      return {
        file: record?.thumbs?.[assetId] ? 'thumb.png' : 'source/placeholder.png',
        url: record?.thumbs?.[assetId] ?? assetThumb(asset),
        ...(!asset.animation && record?.nativeSources?.[assetId]
          ? { native: clone(record.nativeSources[assetId]) }
          : {}),
      }
    },

    async saveAssetVersion(assetId, pngDataURL) {
      const record = requireRecord(ctx.db)
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const data = pngDataURL.trim()
      if (!data.startsWith('data:image/png')) {
        throw new AppError('INVALID_VERSION', '图片数据格式不正确')
      }
      const size = pngSize(data)
      if (!size) throw new AppError('INVALID_VERSION', '无法解析图片数据')
      const now = nowISO()
      const last = asset.versions.reduce((max, version) => Math.max(max, Number(version.id) || 0), 0)
      const id = String(last + 1).padStart(4, '0')
      const oldDimensions = asset.dimensions
      const stillPivot =
        oldDimensions.w > 0 &&
        oldDimensions.h > 0 &&
        (oldDimensions.w !== size.w || oldDimensions.h !== size.h)
          ? {
              x: Math.max(
                0,
                Math.min(size.w - 1, Math.round((asset.pivot.x * size.w) / oldDimensions.w)),
              ),
              y: Math.max(
                0,
                Math.min(size.h - 1, Math.round((asset.pivot.y * size.h) / oldDimensions.h)),
              ),
            }
          : asset.pivot
      const next: Asset = {
        ...clone(asset),
        dimensions: size,
        pivot: stillPivot,
        animation: undefined,
        currentVersion: id,
        versions: [
          ...asset.versions,
          {
            id,
            createdAt: now,
            hash: hashString(data).toString(16).padStart(8, '0').repeat(8),
            metaFile: `versions/${id}/meta.json`,
            size: Math.round((data.length * 3) / 4),
          },
        ],
        updatedAt: now,
      }
      const index = record.assets.findIndex((item) => item.id === assetId)
      record.assets[index] = next
      record.thumbs = { ...record.thumbs, [assetId]: data }
      ctx.commit()
      return clone(next)
    },

    async deleteAssetVersion(assetId, versionId) {
      const record = requireRecord(ctx.db)
      const index = record.assets.findIndex((item) => item.id === assetId)
      if (index < 0) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const asset = record.assets[index]
      if (asset.currentVersion === versionId) {
        throw new AppError('VERSION_CURRENT', '当前版本不能删除，请先保存一个新版本')
      }
      if (!asset.versions.some((version) => version.id === versionId)) {
        throw new AppError('VERSION_NOT_FOUND', '版本不存在', versionId)
      }
      const next: Asset = {
        ...clone(asset),
        versions: asset.versions.filter((version) => version.id !== versionId),
        updatedAt: nowISO(),
      }
      record.assets[index] = next
      ctx.commit()
      return clone(next)
    },

    async restoreAssetVersion(assetId, versionId) {
      const record = requireRecord(ctx.db)
      const index = record.assets.findIndex((item) => item.id === assetId)
      if (index < 0) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const asset = record.assets[index]
      if (versionId === asset.currentVersion) {
        throw new AppError('VERSION_CURRENT', '这个版本已经是当前版本')
      }
      const chosen = asset.versions.find((version) => version.id === versionId)
      if (!chosen) throw new AppError('VERSION_NOT_FOUND', '版本不存在', versionId)
      const last = asset.versions.reduce((max, version) => Math.max(max, Number(version.id) || 0), 0)
      const nextId = String(last + 1).padStart(4, '0')
      const now = nowISO()
      const next: Asset = {
        ...clone(asset),
        currentVersion: nextId,
        versions: [
          ...asset.versions,
          {
            id: nextId,
            createdAt: now,
            hash: hashString(`${assetId}:${nextId}:restore`).toString(16).padStart(8, '0').repeat(8),
            metaFile: `versions/${nextId}/meta.json`,
            size: chosen.size,
          },
        ],
        updatedAt: now,
      }
      record.assets[index] = next
      ctx.commit()
      return clone(next)
    },

    async saveAssetSheet(assetId, pngDataURL, sheet) {
      const record = requireRecord(ctx.db)
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const data = pngDataURL.trim()
      if (!data.startsWith('data:image/png')) {
        throw new AppError('INVALID_VERSION', '图片数据格式不正确')
      }
      const size = pngSize(data)
      if (!size) throw new AppError('INVALID_VERSION', '无法解析图片数据')
      const expected = sheetSize(
        sheet.frameWidth,
        sheet.frameHeight,
        sheet.frameCount,
        sheet.columns,
        sheet.margin,
        sheet.spacing,
      )
      if (size.w !== expected.width || size.h !== expected.height) {
        throw new AppError(
          'INVALID_SHEET',
          '精灵表尺寸与布局不一致',
          `图片为 ${size.w}×${size.h}，按布局应为 ${expected.width}×${expected.height}`,
        )
      }
      const now = nowISO()
      const last = asset.versions.reduce((max, version) => Math.max(max, Number(version.id) || 0), 0)
      const id = String(last + 1).padStart(4, '0')
      const uniform = Math.max(1, Math.round(1000 / Math.max(1, sheet.fps)))
      const tags = Array.from(
        new Set((sheet.tags ?? []).map((tag) => tag.trim()).filter(Boolean)),
      ).slice(0, 12)
      const oldDimensions = asset.dimensions
      const pivot =
        oldDimensions.w > 0 &&
        oldDimensions.h > 0 &&
        (oldDimensions.w !== sheet.frameWidth || oldDimensions.h !== sheet.frameHeight)
          ? {
              x: Math.max(
                0,
                Math.min(
                  sheet.frameWidth - 1,
                  Math.round((asset.pivot.x * sheet.frameWidth) / oldDimensions.w),
                ),
              ),
              y: Math.max(
                0,
                Math.min(
                  sheet.frameHeight - 1,
                  Math.round((asset.pivot.y * sheet.frameHeight) / oldDimensions.h),
                ),
              ),
            }
          : asset.pivot
      const next: Asset = {
        ...clone(asset),
        dimensions: { w: sheet.frameWidth, h: sheet.frameHeight },
        pivot,
        animation: {
          fps: sheet.fps,
          loop: sheet.loop,
          tags: tags.length > 0 ? tags : (asset.animation?.tags ?? []),
          frameWidth: sheet.frameWidth,
          frameHeight: sheet.frameHeight,
          frameCount: sheet.frameCount,
          columns: sheet.columns,
          ...(sheet.durations && sheet.durations.length > 0
            ? {
                frameDurations: Array.from({ length: sheet.frameCount }, (_, index) => {
                  const raw = sheet.durations?.[index]
                  return raw !== undefined && raw > 0
                    ? Math.min(10000, Math.max(10, Math.round(raw)))
                    : uniform
                }),
              }
            : {}),
        },
        currentVersion: id,
        versions: [
          ...asset.versions,
          {
            id,
            createdAt: now,
            hash: hashString(data).toString(16).padStart(8, '0').repeat(8),
            metaFile: `versions/${id}/meta.json`,
            size: Math.round((data.length * 3) / 4),
          },
        ],
        updatedAt: now,
      }
      const index = record.assets.findIndex((item) => item.id === assetId)
      record.assets[index] = next
      record.thumbs = { ...record.thumbs, [assetId]: data }
      ctx.commit()
      return clone(next)
    },

    async exportAsset(assetId) {
      const record = requireRecord(ctx.db)
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      if (!asset.currentVersion) {
        throw new AppError('NO_VERSION', '这个素材还没有可导出的版本')
      }
      const dir = `${record.session.path}\\exports\\${mockExportFolder(record, asset)}\\${asset.currentVersion}`
      const files = ['output.png', 'meta.json']
      if (asset.animation) {
        files.push('frames-aseprite.json', 'frames-texturepacker.json')
        const count = asset.animation.frameCount ?? 0
        for (let index = 0; index < count; index += 1) {
          files.push(`frames/${String(index).padStart(3, '0')}.png`)
        }
      }
      files.push('export.json')
      return { dir, files }
    },

    async openExportsFolder() {
      /* 浏览器预览没有资源管理器；有意不执行任何操作 */
    },

    async previewPostProcess(assetId, options): Promise<PostProcessPreview> {
      const record = requireRecord(ctx.db)
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const input = postProcessInput(record, asset, options)
      const size = postProcessTargetSize({ ...asset, dimensions: { w: input.width, h: input.height } }, options)
      const colors = postProcessColors(record, asset, options)
      const image = input.url
      return {
        source: input.source,
        inputVersion: input.inputVersion,
        sourceHash: input.sourceHash,
        image,
        width: size.w,
        height: size.h,
        colors,
        seam: { leftRight: 0, topBottom: 0 },
        grid: { scale: 1, offsetX: 0, offsetY: 0, confidence: 1 },
        stats: mockPixelStats(size.w, size.h, colors),
        sourceStats: mockPixelStats(input.width, input.height, colors),
        backdrops: { edgeLum: 0, lightContrast: 0, darkContrast: 0, lightShare: 1, darkShare: 1 },
        light: image,
        dark: image,
        simulated: true,
      }
    },

    async inspectAssetQuality(assetId) {
      const record = requireRecord(ctx.db)
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const colors = record.palettes.find((item) => item.id === asset.paletteId)?.colors ?? []
      return {
        version: asset.currentVersion ?? '',
        stats: mockPixelStats(
          Math.max(1, asset.dimensions.w),
          Math.max(1, asset.dimensions.h),
          colors,
        ),
        grid: { scale: 1, offsetX: 0, offsetY: 0, confidence: 1 },
        backdrops: { edgeLum: 0, lightContrast: 0, darkContrast: 0, lightShare: 1, darkShare: 1 },
        issues: [],
      }
    },

    async savePostProcessedVersion(assetId, options) {
      const record = requireRecord(ctx.db)
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const input = postProcessInput(record, asset, options)
      const size = postProcessTargetSize({ ...asset, dimensions: { w: input.width, h: input.height } }, options)
      const now = nowISO()
      const last = asset.versions.reduce((max, version) => Math.max(max, Number(version.id) || 0), 0)
      const id = String(last + 1).padStart(4, '0')
      const next: Asset = {
        ...clone(asset),
        dimensions: { w: size.w, h: size.h },
        animation: undefined,
        currentVersion: id,
        versions: [
          ...asset.versions,
          {
            id,
            createdAt: now,
            hash: hashString(`${assetId}:${id}:${size.w}x${size.h}`)
              .toString(16)
              .padStart(8, '0')
              .repeat(8),
            metaFile: `versions/${id}/meta.json`,
            size: size.w * size.h * 4,
          },
        ],
        updatedAt: now,
      }
      const index = record.assets.findIndex((item) => item.id === assetId)
      record.assets[index] = next
      ctx.commit()
      return clone(next)
    },

    async getEditorSettings() {
      return clone(ctx.editorSettings)
    },

    async saveEditorSettings(settings) {
      const provider =
        settings.stitchProvider === 'comfyui' || settings.stitchProvider === 'openai'
          ? settings.stitchProvider
          : ''
      ctx.editorSettings = {
        showGrid: settings.showGrid !== false,
        openMode: settings.openMode === 'actual' ? 'actual' : 'fit',
        shortcuts: { ...(settings.shortcuts ?? {}) },
        confirmDeleteJob: settings.confirmDeleteJob !== false,
        stitchOverlap: clampStitchPercent(settings.stitchOverlap, 15),
        stitchFeather: clampStitchPercent(settings.stitchFeather, 10),
        stitchProvider: provider,
      }
      return clone(ctx.editorSettings)
    },

    async getUpdateSettings() {
      return clone(ctx.updateSettings)
    },

    async saveUpdateSettings(settings) {
      ctx.updateSettings = {
        channel: settings.channel === 'dev' ? 'dev' : 'stable',
        autoCheck: settings.autoCheck,
      }
      return clone(ctx.updateSettings)
    },

    async checkForUpdates() {
      return {
        currentVersion: '0.1.0-dev',
        available: false,
        channel: ctx.updateSettings.channel,
        checkedAt: new Date().toISOString(),
        message: '浏览器预览模式不检查更新。',
      }
    },

    async downloadUpdate() {
      throw new AppError('UPDATE_UNAVAILABLE', '浏览器预览模式无法下载更新', 'mock')
    },
  }
}
