/**
 * 面向地图与色板的 mock 平台方法。基于共享上下文的普通函数，
 * 由 createMockPlatform 组合而成。
 */
import type { Platform } from '../types'
import type { MockContext } from './context'
import { AppError } from '../../lib/errors'
import { clone, currentRecord, mapSummary, mockMapFolder, normalizeMockMap, recordMaps, requireRecord, safeExportName } from './model'
import type { MapTile, Palette } from '../../domain/types'
import { newID } from '../../lib/utils'
import { mapSnapshotKey, stableJSON } from '../../maps/sourceSnapshot'

export function mapMethods(ctx: MockContext): Partial<Platform> {
  return {
    async listMaps() {
      const record = currentRecord(ctx.db)
      if (!record) return []
      return recordMaps(record)
        .map(mapSummary)
        .sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime())
    },

    async loadMap(id) {
      const record = requireRecord(ctx.db)
      const map = recordMaps(record).find((item) => item.id === id)
      if (!map) throw new AppError('MAP_NOT_FOUND', '地图不存在', id)
      return clone(map)
    },

    async saveMap(map) {
      const record = requireRecord(ctx.db)
      const next = normalizeMockMap(map)
      const maps = recordMaps(record)
      const index = maps.findIndex((item) => item.id === next.id)
      if (index >= 0) maps[index] = next
      else maps.push(next)
      ctx.commit()
      return clone(next)
    },

    async expandMap(id, options) {
      const record = requireRecord(ctx.db)
      const map = recordMaps(record).find((item) => item.id === id)
      if (!map) throw new AppError('MAP_NOT_FOUND', '地图不存在', id)
      const edges = [options.top, options.right, options.bottom, options.left].map((edge) =>
        Math.max(0, Math.trunc(edge)),
      )
      if (edges.some((edge) => edge > 256)) {
        throw new AppError('INVALID_MAP', '单边最多扩展 256 格')
      }
      const [top, right, bottom, left] = edges as [number, number, number, number]
      if (top + right + bottom + left === 0) {
        throw new AppError('INVALID_MAP', '请至少在一个方向扩展')
      }
      const next = clone(map)
      next.width += left + right
      next.height += top + bottom
      if (next.width > 1024 || next.height > 1024) {
        throw new AppError('INVALID_MAP', '扩展后地图不能超过 1024 格')
      }
      if (left || top) {
        for (const layer of next.layers) {
          for (const tile of layer.tiles) {
            tile.x += left
            tile.y += top
          }
        }
        for (const object of next.objects) {
          object.x += left
          object.y += top
        }
        for (const height of next.heights ?? []) {
          height.x += left
          height.y += top
        }
      }
      const saved = normalizeMockMap(next)
      const index = recordMaps(record).findIndex((item) => item.id === saved.id)
      if (index >= 0) record.maps![index] = saved
      ctx.commit()
      return clone(saved)
    },

    async applyMapFromImage(id, assetId) {
      const record = requireRecord(ctx.db)
      const map = recordMaps(record).find((item) => item.id === id)
      if (!map) throw new AppError('MAP_NOT_FOUND', '地图不存在', id)
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const next = clone(map)
      const columns = Math.max(1, Math.floor(asset.dimensions.w / next.tileSize))
      const rows = Math.max(1, Math.floor(asset.dimensions.h / next.tileSize))
      const setIndex = next.tilesets.length
      next.tilesets.push({
        id: newID(),
        assetId,
        tileSize: next.tileSize,
        columns,
        tileCount: columns * rows,
      })
      const tiles: MapTile[] = []
      for (let y = 0; y < Math.min(rows, next.height); y += 1) {
        for (let x = 0; x < Math.min(columns, next.width); x += 1) {
          tiles.push({ x, y, set: setIndex, tile: y * columns + x })
        }
      }
      const ground = next.layers.find((layer) => layer.type === 'ground')
      if (ground) {
        ground.tiles = tiles
      } else {
        next.layers.unshift({
          id: newID(),
          name: '地面',
          type: 'ground',
          elevation: 0,
          visible: true,
          opacity: 1,
          tiles,
        })
      }
      const saved = normalizeMockMap(next)
      const index = recordMaps(record).findIndex((item) => item.id === saved.id)
      if (index >= 0) record.maps![index] = saved
      ctx.commit()
      return clone(saved)
    },

    async applyMapOutpaint(id, assetId, options) {
      const record = requireRecord(ctx.db)
      const map = recordMaps(record).find((item) => item.id === id)
      if (!map) throw new AppError('MAP_NOT_FOUND', '地图不存在', id)
      if (map.orientation === 'isometric') {
        throw new AppError('MAP_UNSUPPORTED_ORIENTATION', '等距地图暂不支持 AI 扩边')
      }
      const asset = record.assets.find((item) => item.id === assetId)
      if (!asset) throw new AppError('ASSET_NOT_FOUND', '素材文件不存在', assetId)
      const next = clone(map)
      next.width += Math.max(0, options.left) + Math.max(0, options.right)
      next.height += Math.max(0, options.top) + Math.max(0, options.bottom)
      for (const layer of next.layers) {
        for (const tile of layer.tiles) {
          tile.x += Math.max(0, options.left)
          tile.y += Math.max(0, options.top)
        }
      }
      for (const object of next.objects) {
        object.x += Math.max(0, options.left)
        object.y += Math.max(0, options.top)
      }
      next.layers.push({
        id: newID(),
        name: 'AI 扩边',
        type: 'decoration',
        elevation: 0,
        visible: true,
        opacity: 1,
        tiles: [],
      })
      const saved = normalizeMockMap(next)
      const index = recordMaps(record).findIndex((item) => item.id === saved.id)
      if (index >= 0) record.maps![index] = saved
      ctx.commit()
      return clone(saved)
    },

    async getMapOutpaintVersion(source) {
      const record = requireRecord(ctx.db)
      // 浏览器演示没有原生图像文件；仅绑定 mock 的地图与图集记录。
      return `mock:${mapSnapshotKey(source)}:${stableJSON(source.tilesets.map((set) =>
        record.assets.find((asset) => asset.id === set.assetId) ?? null,
      ))}`
    },

    async previewMapOutpaint(source, _imageDataURL, options) {
      if (source.orientation === 'isometric') {
        throw new AppError('MAP_UNSUPPORTED_ORIENTATION', '等距地图暂不支持 AI 扩边')
      }
      const sourceVersion = await mapMethods(ctx).getMapOutpaintVersion!(source)
      const map = clone(source)
      map.width += Math.max(0, options.left) + Math.max(0, options.right)
      map.height += Math.max(0, options.top) + Math.max(0, options.bottom)
      for (const layer of map.layers) {
        for (const tile of layer.tiles) {
          tile.x += Math.max(0, options.left)
          tile.y += Math.max(0, options.top)
        }
      }
      for (const object of map.objects) {
        object.x += Math.max(0, options.left)
        object.y += Math.max(0, options.top)
      }
      map.layers.push({
        id: newID(), name: 'AI 扩边', type: 'decoration', elevation: 0, visible: true, opacity: 1, tiles: [],
      })
      const newCells = (map.width * map.height) - (source.width * source.height)
      return {
        sourceVersion,
        map,
        newCells,
        matchedCells: 0,
        transparentCells: newCells,
        highDifferenceCells: 0,
        averageDifference: 0,
      }
    },

    async applyMapOutpaintAtVersion(id, assetId, options, expectedSourceVersion) {
      const record = requireRecord(ctx.db)
      const map = recordMaps(record).find((item) => item.id === id)
      if (!map) throw new AppError('MAP_NOT_FOUND', '地图不存在', id)
      if (!expectedSourceVersion || await mapMethods(ctx).getMapOutpaintVersion!(map) !== expectedSourceVersion) {
        throw new AppError('MAP_OUTPAINT_STALE', '地图已变化，请重新生成扩边结果')
      }
      const apply = mapMethods(ctx).applyMapOutpaint
      if (!apply) throw new AppError('MAP_OUTPAINT_UNAVAILABLE', '地图扩边不可用')
      return apply(id, assetId, options)
    },

    async deleteMap(id) {
      const record = requireRecord(ctx.db)
      const before = recordMaps(record).length
      record.maps = recordMaps(record).filter((map) => map.id !== id)
      if (record.maps.length === before) {
        throw new AppError('MAP_NOT_FOUND', '地图不存在', id)
      }
      ctx.commit()
    },

    async exportMap(id, format = 'tiled') {
      const record = requireRecord(ctx.db)
      const map = recordMaps(record).find((item) => item.id === id)
      if (!map) throw new AppError('MAP_NOT_FOUND', '地图不存在', id)
      const folder = mockMapFolder(record, map)
      const dir = `${record.session.path}\\exports\\maps\\${format === 'godot' ? `${folder}-godot` : folder}`
      const base = safeExportName(map.name)
      const images = map.tilesets.map((set, index) => {
        const asset = record.assets.find((item) => item.id === set.assetId)
        return `tileset-${index + 1}-${safeExportName(asset?.name ?? set.id)}.png`
      })
      const files: string[] = []
      if (format !== 'godot') {
        images.forEach((image) => files.push(image.replace(/\.png$/, '.tsx'), image))
        files.push(`${base}.tmx`, `${base}.json`)
      }
      if (format !== 'tiled') {
        files.push(
          'project.godot',
          `${base}.tscn`,
          `${base}.tres`,
          `${base}.json`,
          'pixelbench_tiles.gd',
          'roof_fade.gd',
          'README.txt',
          ...images,
        )
      }
      return { dir, files, format }
    },

    async listPalettes() {
      const record = currentRecord(ctx.db)
      if (!record) return []
      return clone(record.palettes)
    },

    async savePalette(palette) {
      const record = requireRecord(ctx.db)
      const name = palette.name.trim()
      if (!name) throw new AppError('INVALID_PALETTE', '调色板名称不能为空')
      if (palette.colors.length < 1) throw new AppError('INVALID_PALETTE', '调色板至少需要一种颜色')
      const next: Palette = { ...clone(palette), name, colors: [...palette.colors] }
      const index = record.palettes.findIndex((item) => item.id === next.id)
      if (index >= 0) record.palettes[index] = next
      else record.palettes.push(next)
      ctx.commit()
      return clone(next)
    },

    async deletePalette(id) {
      const record = requireRecord(ctx.db)
      if (id === record.session.project.settings.defaultPaletteId) {
        throw new AppError('PALETTE_DEFAULT', '不能删除项目默认调色板，先把默认切换成其他调色板')
      }
      const assets = record.assets.filter((asset) => asset.paletteId === id).length
      const quests = record.quests.filter((quest) => quest.brief?.paletteId === id).length
      if (assets + quests > 0) {
        throw new AppError(
          'PALETTE_IN_USE',
          `这个调色板还被 ${assets} 个素材、${quests} 个任务引用，先改掉引用再删`,
        )
      }
      const index = record.palettes.findIndex((item) => item.id === id)
      if (index < 0) throw new AppError('PALETTE_NOT_FOUND', '调色板不存在')
      record.palettes.splice(index, 1)
      ctx.commit()
    },
  }
}
