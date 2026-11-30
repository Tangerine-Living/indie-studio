/** Browser-only stitching drafts. Canvas previews are not proof of native pixel/export parity. */
import type { GameMap } from '../../domain/types'
import type {
  MapStitchPlatform, MapStitchUpdate, MapStitchWorkspace,
  StitchFeather, StitchRect,
} from '../../maps/stitchTypes'
import { parseMapStitch, parseMapStitchFrames, parseMapStitchPreview } from '../../maps/stitchTypes'
import { AppError } from '../../lib/errors'
import { newID } from '../../lib/utils'
import type { MockContext } from './context'
import type { MockProjectRecord, MockStitchDraft } from './model'
import { clone, MOCK_ID, recordMaps, requireRecord } from './model'
import { mapMethods } from './mapMethods'

const MAX_SIDE = 8192
const MAX_BLOCK_SIDE = 2048
const MAX_SPLIT = 128
const MAX_PIXELS = 16 * 1024 * 1024
const MAX_BYTES = 32 * 1024 * 1024
const MOCK_WARNING = '浏览器模拟：Canvas 预览不证明原生像素、图集或导出一致性；采用拼接须在桌面端完成。'
const invalid = (message: string) => new AppError('MAP_STITCH_INVALID', message)
const jobError = (message: string) => new AppError('MAP_STITCH_JOB', message)
const stale = () => new AppError('MAP_STITCH_STALE', '地图或图集已变化，请重置后重新开始')

function sizeOK(width: number, height: number): boolean {
  return Number.isInteger(width) && Number.isInteger(height) && width > 0 && height > 0 &&
    width <= MAX_SIDE && height <= MAX_SIDE && width * height <= MAX_PIXELS
}
function percentOK(value: number): boolean { return Number.isFinite(value) && value >= 0 && value <= 50 }
function optionsOK(split: number, x: number, y: number) {
  if (split < 4 || split > MAX_SPLIT || split % 4 !== 0) {
    throw invalid('区块布局必须是 4 的倍数，最多 128 块')
  }
  if (!percentOK(x) || !percentOK(y)) throw invalid('重叠比例必须在 0 到 50 之间')
}

/** 与 Go 侧一致：地图太大时自动细分，保证每个块不超过模型上限。 */
function fitSplit(ws: MapStitchWorkspace, split: number): number {
  let n = Math.max(1, Math.floor(split / 4))
  const w = ws.sourceMap.width * ws.sourceMap.tileSize
  const h = ws.sourceMap.height * ws.sourceMap.tileSize
  const t = ws.sourceMap.tileSize
  while (n < MAX_SPLIT / 4) {
    const bw = Math.ceil(w / n / t) * t
    const bh = Math.ceil(h / n / t) * t
    if (bw * (1 + ws.overlapX / 100) <= MAX_BLOCK_SIDE && bh * (1 + ws.overlapY / 100) <= MAX_BLOCK_SIDE) break
    n += 1
  }
  return n * 4
}

/** 把过大的核心矩形按瓦片网格切分（继续向外扩展时使用）。 */
function subdivideCore(r: StitchRect, tile: number, maxBlock: number): StitchRect[] {
  if (r.width <= maxBlock && r.height <= maxBlock) return [r]
  const kx = Math.max(1, Math.ceil(r.width / maxBlock))
  const ky = Math.max(1, Math.ceil(r.height / maxBlock))
  const cw = Math.ceil(r.width / tile / kx) * tile
  const ch = Math.ceil(r.height / tile / ky) * tile
  const out: StitchRect[] = []
  for (let iy = 0; iy < ky; iy += 1) {
    for (let ix = 0; ix < kx; ix += 1) {
      const x = r.x + ix * cw
      const y = r.y + iy * ch
      const width = Math.min(cw, r.x + r.width - x)
      const height = Math.min(ch, r.y + r.height - y)
      if (width > 0 && height > 0) out.push({ x, y, width, height })
    }
  }
  return out
}
function featherOK(f: StitchFeather | undefined): asserts f is StitchFeather {
  if (!f || ![f.top, f.right, f.bottom, f.left].every(percentOK)) throw invalid('羽化比例必须在 0 到 50 之间')
}
function imageSize(block: StitchRect) {
  if (block.width < 64 || block.height < 64 || block.width > 2048 || block.height > 2048) {
    throw invalid('AI 区块尺寸必须在 64 到 2048 像素之间')
  }
}
function initialCores(ws: MapStitchWorkspace): StitchRect[] {
  const t = ws.sourceMap.tileSize, w = ws.sourceMap.width, h = ws.sourceMap.height, n = ws.split / 4
  const bw = Math.ceil(w / n) * t, bh = Math.ceil(h / n) * t
  const cores: StitchRect[] = []
  for (let side = 0; side < 4; side++) for (let i = 0; i < n; i++) {
    const x0 = Math.floor(i * w / n) * t, x1 = Math.floor((i + 1) * w / n) * t
    const y0 = Math.floor(i * h / n) * t, y1 = Math.floor((i + 1) * h / n) * t
    cores.push(side === 0 ? { x: x0, y: -bh, width: x1 - x0, height: bh }
      : side === 1 ? { x: w * t, y: y0, width: bw, height: y1 - y0 }
        : side === 2 ? { x: x0, y: h * t, width: x1 - x0, height: bh }
          : { x: -bw, y: y0, width: bw, height: y1 - y0 })
  }
  return cores
}
function addBlock(draft: MockStitchDraft, core: StitchRect) {
  const ws = draft.workspace, t = ws.sourceMap.tileSize, w = ws.sourceMap.width * t, h = ws.sourceMap.height * t
  const ox = Math.round(core.width / t * ws.overlapX / 100) * t
  const oy = Math.round(core.height / t * ws.overlapY / 100) * t
  const r = { ...core }
  if (core.x >= w) { r.x -= ox; r.width += ox }
  if (core.x + core.width <= 0) r.width += ox
  if (core.y >= h) { r.y -= oy; r.height += oy }
  if (core.y + core.height <= 0) r.height += oy
  if (core.y < 0 || core.y >= h) {
    if (core.x > 0) { r.x -= ox; r.width += ox }
    if (core.x + core.width < w) r.width += ox
  }
  if (core.x < 0 || core.x >= w) {
    if (core.y > 0) { r.y -= oy; r.height += oy }
    if (core.y + core.height < h) r.height += oy
  }
  const minimum = Math.ceil(64 / t) * t
  if (r.width < minimum) { if (core.x < 0) r.x -= minimum - r.width; r.width = minimum }
  if (r.height < minimum) { if (core.y < 0) r.y -= minimum - r.height; r.height = minimum }
  for (const rect of [r, core]) {
    if (!sizeOK(rect.width, rect.height) || [rect.x, rect.y, rect.width, rect.height].some((v) => v % t !== 0) ||
        rect.x < -MAX_SIDE || rect.y < -MAX_SIDE || rect.x + rect.width > MAX_SIDE || rect.y + rect.height > MAX_SIDE) {
      throw invalid('拼接区块尺寸或位置超出限制')
    }
  }
  if (ws.blocks.length >= 128) throw invalid('拼接区块不能超过 128 个')
  const id = newID()
  ws.blocks.push({ ...r, id, hasImage: false, hasCandidate: false, feather: { top: 10, right: 10, bottom: 10, left: 10 } })
  draft.cores[id] = { ...core }
}
function expand(draft: MockStitchDraft, id: string) {
  const ws = draft.workspace, b = ws.blocks.find((item) => item.id === id)
  let cores: StitchRect[]
  if (id === 'center') cores = initialCores(ws)
  else {
    if (!b?.hasImage) throw new AppError('MAP_STITCH_EXPAND', '只能从中心或已确认的区块向外扩展')
    const r = draft.cores[id]!, t = ws.sourceMap.tileSize
    cores = []
    if (r.y < 0) cores.push({ ...r, y: r.y - r.height })
    if (r.x >= ws.sourceMap.width * t) cores.push({ ...r, x: r.x + r.width })
    if (r.y >= ws.sourceMap.height * t) cores.push({ ...r, y: r.y + r.height })
    if (r.x < 0) cores.push({ ...r, x: r.x - r.width })
  }
  // 新块若超过模型上限，按瓦片网格再切分，而不是报错。
  const limit = Math.floor(MAX_BLOCK_SIDE / (1 + Math.max(ws.overlapX, ws.overlapY) / 100))
  cores = cores.flatMap((core) => subdivideCore(core, ws.sourceMap.tileSize, limit))

  let added = 0
  for (const core of cores) {
    if (Object.values(draft.cores).some((r) => r.x === core.x && r.y === core.y && r.width === core.width && r.height === core.height)) continue
    addBlock(draft, core); added++
  }
  if (!added) throw new AppError('MAP_STITCH_EXPAND', '这些方向已有区块，请从外侧已完成区块继续扩展')
}

/** Check compressed bytes/IHDR before letting the browser allocate a decoded image. */
function pngHeader(url: string, width: number, height: number) {
  const prefix = 'data:image/png;base64,'
  if (typeof url !== 'string' || !url.startsWith(prefix) || url.length > prefix.length + Math.ceil(MAX_BYTES / 3) * 4) {
    throw invalid('仅支持 32 MB 以内的 PNG 图片')
  }
  const encoded = url.slice(prefix.length)
  if (!encoded || encoded.length % 4 || !/^[A-Za-z0-9+/]*={0,2}$/.test(encoded)) throw invalid('PNG 图片编码无效')
  const bytes = encoded.length / 4 * 3 - (encoded.endsWith('==') ? 2 : encoded.endsWith('=') ? 1 : 0)
  if (bytes < 45 || bytes > MAX_BYTES) throw invalid('PNG 图片大小无效')
  const raw = atob(encoded.slice(0, 44))
  const uint = (i: number) => (raw.charCodeAt(i) * 0x1000000 + raw.charCodeAt(i + 1) * 0x10000 + raw.charCodeAt(i + 2) * 0x100 + raw.charCodeAt(i + 3)) >>> 0
  if ([137, 80, 78, 71, 13, 10, 26, 10].some((b, i) => raw.charCodeAt(i) !== b) || uint(8) !== 13 || raw.slice(12, 16) !== 'IHDR') throw invalid('PNG 图片头无效')
  const actualW = uint(16), actualH = uint(20)
  if (!sizeOK(actualW, actualH) || actualW !== width || actualH !== height) {
    throw invalid(`图片尺寸必须精确匹配 ${width}×${height}，请先裁剪或适配`)
  }
}
async function readPNG(url: string, width: number, height: number): Promise<HTMLImageElement> {
  pngHeader(url, width, height)
  return new Promise((resolve, reject) => {
    const image = new Image()
    const timer = setTimeout(() => { image.onload = null; image.onerror = null; reject(invalid('PNG 图片解码超时')) }, 10000)
    image.onload = () => {
      clearTimeout(timer)
      if (image.naturalWidth !== width || image.naturalHeight !== height) reject(invalid('PNG 图片尺寸无效'))
      else resolve(image)
    }
    image.onerror = () => { clearTimeout(timer); reject(invalid('无法解码完整的 PNG 图片')) }
    image.src = url
  })
}
function canvas(width: number, height: number) {
  if (!sizeOK(width, height)) throw invalid('拼接合成范围超过 8192 边长或 16M 像素限制')
  const element = document.createElement('canvas'); element.width = width; element.height = height
  const context = element.getContext('2d')
  if (!context) throw new AppError('MAP_STITCH_CANVAS', '浏览器无法创建拼接预览画布')
  context.imageSmoothingEnabled = false
  return { element, context }
}
async function pixels(url: string, width: number, height: number): Promise<ImageData> {
  const image = await readPNG(url, width, height), { context } = canvas(width, height)
  context.drawImage(image, 0, 0)
  return context.getImageData(0, 0, width, height)
}
function dataURL(image: ImageData): string {
  const { element, context } = canvas(image.width, image.height)
  context.putImageData(image, 0, 0)
  return element.toDataURL('image/png')
}
function edgeFade(x: number, y: number, w: number, h: number, f: StitchFeather): number {
  let weight = 1
  for (const [distance, span, percent] of [[x, w, f.left], [w - 1 - x, w, f.right], [y, h, f.top], [h - 1 - y, h, f.bottom]]) {
    if (percent! > 0) weight = Math.min(weight, distance! / (span! * percent! / 100))
  }
  return Math.max(0, weight)
}
async function compose(draft: MockStitchDraft, candidate: string, skip = '') {
  const ws = draft.workspace, t = ws.sourceMap.tileSize, width = ws.sourceMap.width * t, height = ws.sourceMap.height * t
  if (candidate && !ws.blocks.some((b) => b.id === candidate && b.hasCandidate)) throw new AppError('MAP_STITCH_CANDIDATE', '没有待比较的候选图片')
  let x = 0, y = 0, right = width, bottom = height
  for (const b of ws.blocks) {
    if (b.id === skip || (!b.hasImage && !(b.id === candidate && b.hasCandidate))) continue
    x = Math.min(x, b.x); y = Math.min(y, b.y); right = Math.max(right, b.x + b.width); bottom = Math.max(bottom, b.y + b.height)
  }
  const bounds: StitchRect = { x, y, width: right - x, height: bottom - y }
  const { context } = canvas(bounds.width, bounds.height)
  const out = context.createImageData(bounds.width, bounds.height), center = await pixels(draft.centerPNG, width, height)
  const restoreCenter = () => {
    for (let row = 0; row < height; row++) out.data.set(center.data.subarray(row * width * 4, (row + 1) * width * 4), ((row - y) * bounds.width - x) * 4)
  }
  restoreCenter()
  for (const b of ws.blocks) {
    if (b.id === skip) continue
    const url = b.id === candidate ? draft.images[b.id]?.candidate : draft.images[b.id]?.accepted
    if (!url) continue
    const source = await pixels(url, b.width, b.height)
    for (let sy = 0; sy < b.height; sy++) for (let sx = 0; sx < b.width; sx++) {
      const si = (sy * b.width + sx) * 4, di = ((b.y - y + sy) * bounds.width + b.x - x + sx) * 4
      if (!source.data[si + 3]) continue
      if (!out.data[di + 3]) { out.data.set(source.data.subarray(si, si + 4), di); continue }
      const sa = source.data[si + 3]! / 255 * edgeFade(sx, sy, b.width, b.height, b.feather)
      if (!sa) continue
      const da = out.data[di + 3]! / 255, a = sa + da * (1 - sa)
      for (let channel = 0; channel < 3; channel++) out.data[di + channel] = Math.round((source.data[si + channel]! * sa + out.data[di + channel]! * da * (1 - sa)) / a)
      out.data[di + 3] = Math.round(a * 255)
    }
  }
  // Src semantics: even transparent center pixels replace generated pixels.
  restoreCenter()
  return { image: out, bounds }
}
/** Count exact browser pixels, comparing hash collisions byte-for-byte; no nearest-tile matching. */
function countTiles(image: ImageData, bounds: StitchRect, source: GameMap) {
  const t = source.tileSize, data = image.data, buckets = new Map<number, number[]>()
  let newCells = 0, uniqueTiles = 0
  const equal = (a: number, b: number) => {
    for (let row = 0; row < t; row++) for (let col = 0; col < t * 4; col++) {
      if (data[a + row * image.width * 4 + col] !== data[b + row * image.width * 4 + col]) return false
    }
    return true
  }
  for (let y = 0; y < image.height; y += t) for (let x = 0; x < image.width; x += t) {
    const gx = x + bounds.x, gy = y + bounds.y
    if (gx >= 0 && gy >= 0 && gx < source.width * t && gy < source.height * t) continue
    const offset = (y * image.width + x) * 4
    let hash = 2166136261, opaque = false
    for (let row = 0; row < t; row++) for (let col = 0; col < t * 4; col++) {
      const value = data[offset + row * image.width * 4 + col]!
      if (col % 4 === 3 && value) opaque = true
      hash = Math.imul(hash ^ value, 16777619)
    }
    if (!opaque) continue
    newCells++
    const matches = buckets.get(hash) ?? []
    if (matches.some((previous) => equal(previous, offset))) continue
    matches.push(offset); buckets.set(hash, matches); uniqueTiles++
  }
  return { newCells, uniqueTiles, requiredTilesets: Math.ceil(uniqueTiles / 4096) }
}

export function stitchMethods(ctx: MockContext): MapStitchPlatform {
  // Serialize async image decodes, just as the Go stitching mutex serializes publications.
  let tail: Promise<unknown> = Promise.resolve()
  function serial<T>(action: () => Promise<T>): Promise<T> {
    const result = tail.then(action)
    tail = result.catch(() => {})
    return result
  }
  function sameProject(record: MockProjectRecord) {
    if (requireRecord(ctx.db) !== record) throw new AppError('MAP_STITCH_PROJECT', '项目已切换，拼接操作未发布')
  }
  function load(mapId: string, workspaceId: string, revision: number) {
    if (!MOCK_ID.test(mapId) || !MOCK_ID.test(workspaceId)) throw invalid('拼接工作区 ID 不合法')
    const record = requireRecord(ctx.db), draft = record.stitchWorkspaces?.[mapId]
    if (!draft || draft.workspace.id !== workspaceId) throw new AppError('MAP_STITCH_NOT_FOUND', '活动拼接工作区不存在或已重置')
    if (!Number.isInteger(revision) || revision < 0 || draft.workspace.revision !== revision) throw new AppError('MAP_STITCH_REVISION', '拼接工作区已变化，请刷新后重试')
    return { record, draft: clone(draft) }
  }
  function mutable(ws: MapStitchWorkspace) {
    if (ws.applied) throw new AppError('MAP_STITCH_APPLIED', '拼接工作区已应用，请重置后重新开始')
  }
  async function version(source: GameMap) { return mapMethods(ctx).getMapOutpaintVersion!(source) }
  function current(record: MockProjectRecord, mapId: string) {
    const map = recordMaps(record).find((m) => m.id === mapId)
    if (!map) throw new AppError('MAP_NOT_FOUND', '地图不存在', mapId)
    return map
  }
  return {
    getMapStitch(mapId) {
      return serial(async () => {
        const draft = requireRecord(ctx.db).stitchWorkspaces?.[mapId]
        return draft ? parseMapStitch(clone(draft.workspace)) : null
      })
    },
    createMapStitch(source, centerPNG, split, overlapX, overlapY) {
      source = clone(source)
      if (source.orientation === 'isometric') {
        throw new AppError('MAP_UNSUPPORTED_ORIENTATION', '等距地图暂不支持地图拼接')
      }
      return serial(async () => {
        optionsOK(split, overlapX, overlapY)
        if (!MOCK_ID.test(source.id)) throw invalid('地图 ID 不合法')
        const record = requireRecord(ctx.db)
        if (record.stitchWorkspaces?.[source.id]) throw new AppError('MAP_STITCH_EXISTS', '已有拼接工作区，请明确重置后重新开始')
        const snapshot = clone(current(record, source.id)), sourceVersion = await version(snapshot)
        if (sourceVersion !== await version(source)) throw stale()
        const width = snapshot.width * snapshot.tileSize, height = snapshot.height * snapshot.tileSize
        await readPNG(centerPNG, width, height)
        sameProject(record)
        if (sourceVersion !== await version(current(record, source.id))) throw stale()
        const workspace: MapStitchWorkspace = { schemaVersion: 1, id: newID(), mapId: source.id, sourceMap: snapshot, sourceVersion, revision: 0, split, overlapX, overlapY, blocks: [] }
        workspace.split = fitSplit(workspace, split)
        const draft: MockStitchDraft = { workspace, centerPNG, cores: {}, images: {} }
        for (const core of initialCores(workspace)) addBlock(draft, core)
        const result = parseMapStitch(clone(workspace))
        sameProject(record)
        record.stitchWorkspaces = { ...record.stitchWorkspaces, [source.id]: draft }
        ctx.commit()
        return result
      })
    },
    updateMapStitch(mapId, workspaceId, revision, input) {
      // Capture caller-owned update values before any async image decode.
      const update: MapStitchUpdate = clone(input)
      return serial(async () => {
        const { record, draft } = load(mapId, workspaceId, revision), ws = draft.workspace
        mutable(ws)
        const b = ws.blocks.find((item) => item.id === update.blockId), pending = ws.blocks.find((item) => item.jobId)
        if (pending) {
          if (!['upload', 'unbindJob'].includes(update.action) || !b || b.id !== pending.id || update.jobId !== pending.jobId || update.jobRevision !== pending.jobRevision) throw jobError('生成任务进行中，须等待结果或解除对应任务')
        } else if (update.jobId && update.action !== 'bindJob') throw jobError('生成任务已失效，不能覆盖当前区块')
        if (!['layout', 'expand'].includes(update.action) && !b) throw invalid('区块不存在')
        switch (update.action) {
          case 'layout':
            if (ws.blocks.some((block) => block.hasImage || block.hasCandidate)) throw new AppError('MAP_STITCH_LAYOUT', '已有图片或候选的区块不能重新布局')
            optionsOK(update.split || ws.split, update.overlapX ?? 0, update.overlapY ?? 0)
            ws.split = fitSplit(ws, update.split || ws.split)
            ws.overlapX = update.overlapX ?? 0; ws.overlapY = update.overlapY ?? 0
            ws.blocks = []; draft.cores = {}; draft.images = {}
            for (const core of initialCores(ws)) addBlock(draft, core)
            break
          case 'expand': expand(draft, update.blockId ?? ''); break
          case 'upload':
            await readPNG(update.imageDataURL ?? '', b!.width, b!.height)
            draft.images[b!.id] = { ...draft.images[b!.id], candidate: update.imageDataURL }
            b!.hasCandidate = true; delete b!.jobId; delete b!.jobRevision
            break
          case 'confirm': {
            const refs = draft.images[b!.id]
            if (!b!.hasCandidate || !refs?.candidate) throw new AppError('MAP_STITCH_CANDIDATE', '没有待确认的候选图片')
            refs.accepted = refs.candidate; delete refs.candidate
            b!.hasImage = true; b!.hasCandidate = false
            break
          }
          case 'discardCandidate':
            if (draft.images[b!.id]) delete draft.images[b!.id]!.candidate
            b!.hasCandidate = false
            break
          case 'remove': delete draft.images[b!.id]; b!.hasImage = false; b!.hasCandidate = false; break
          case 'feather': featherOK(update.feather); b!.feather = { ...update.feather }; break
          case 'bindJob':
            if (!update.jobId || !MOCK_ID.test(update.jobId) || update.jobRevision !== revision) throw jobError('生成任务或模板版本无效')
            imageSize(b!)
            b!.jobId = update.jobId; b!.jobRevision = update.jobRevision
            break
          case 'unbindJob':
            if (!pending) throw jobError('没有匹配的待处理任务')
            delete b!.jobId; delete b!.jobRevision
            break
          default: throw invalid('未知的拼接操作')
        }
        ws.revision++
        const result = parseMapStitch(clone(ws))
        sameProject(record)
        record.stitchWorkspaces![mapId] = draft
        ctx.commit()
        return result
      })
    },
    previewMapStitch(mapId, workspaceId, revision, candidateBlockId) {
      return serial(async () => {
        const { record, draft } = load(mapId, workspaceId, revision)
        const { image, bounds } = await compose(draft, candidateBlockId)
        const stats = countTiles(image, bounds, draft.workspace.sourceMap)
        const unchanged = await version(current(record, mapId)) === draft.workspace.sourceVersion
        sameProject(record)
        return parseMapStitchPreview({ imageDataURL: dataURL(image), bounds, ...stats, canApply: false, warning: `${MOCK_WARNING}${unchanged ? '' : ' 来源地图或图集已变化，须重置。'}` })
      })
    },
    getMapStitchTemplate(mapId, workspaceId, revision, blockId) {
      return serial(async () => {
        const { record, draft } = load(mapId, workspaceId, revision)
        mutable(draft.workspace)
        const block = draft.workspace.blocks.find((b) => b.id === blockId)
        if (!block) throw invalid('区块不存在')
        imageSize(block)
        const { image, bounds } = await compose(draft, '', blockId)
        const { context } = canvas(block.width, block.height)
        const base = context.createImageData(block.width, block.height), mask = context.createImageData(block.width, block.height)
        for (let y = 0; y < block.height; y++) for (let x = 0; x < block.width; x++) {
          const sx = block.x + x - bounds.x, sy = block.y + y - bounds.y, index = (y * block.width + x) * 4, si = (sy * image.width + sx) * 4
          const covered = sx >= 0 && sy >= 0 && sx < image.width && sy < image.height && image.data[si + 3] !== 0
          if (covered) base.data.set(image.data.subarray(si, si + 4), index)
          const value = covered ? 0 : 255
          mask.data.set([value, value, value, 255], index)
        }
        sameProject(record)
        return parseMapStitchFrames({ base: dataURL(base), mask: dataURL(mask), width: block.width, height: block.height })
      })
    },
    applyMapStitch(mapId, workspaceId, revision) {
      return serial(async () => {
        const { draft } = load(mapId, workspaceId, revision)
        mutable(draft.workspace)
        throw new AppError('MAP_STITCH_MOCK_UNSUPPORTED', MOCK_WARNING)
      })
    },
    resetMapStitch(mapId, workspaceId, revision) {
      return serial(async () => {
        const { record, draft } = load(mapId, workspaceId, revision)
        record.stitchArchives = [...(record.stitchArchives ?? []), draft]
        delete record.stitchWorkspaces![mapId]
        ctx.commit()
      })
    },
  }
}
