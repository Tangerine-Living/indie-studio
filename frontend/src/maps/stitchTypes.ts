import { z } from 'zod'
import { mapSchema } from '../domain/schema'
import type { GameMap } from '../domain/types'

export interface StitchRect { x: number; y: number; width: number; height: number }
export interface StitchFeather { top: number; right: number; bottom: number; left: number }
export interface MapStitchBlock extends StitchRect {
  id: string
  hasImage: boolean
  hasCandidate: boolean
  feather: StitchFeather
  jobId?: string
  jobRevision?: number
}
export interface MapStitchWorkspace {
  schemaVersion: number
  id: string
  mapId: string
  sourceVersion: string
  sourceMap: GameMap
  revision: number
  split: number
  overlapX: number
  overlapY: number
  blocks: MapStitchBlock[]
  applied?: boolean
}
export interface MapStitchUpdate {
  action: 'layout' | 'expand' | 'upload' | 'confirm' | 'discardCandidate' | 'feather' | 'remove' | 'bindJob' | 'unbindJob'
  blockId?: string
  imageDataURL?: string
  split?: number
  overlapX?: number
  overlapY?: number
  feather?: StitchFeather
  jobId?: string
  jobRevision?: number
}
export interface MapStitchPreview {
  imageDataURL: string
  bounds: StitchRect
  newCells: number
  uniqueTiles: number
  requiredTilesets: number
  canApply: boolean
  warning: string
}
export interface MapStitchFrames { base: string; mask: string; width: number; height: number }

const integer = z.number().int().finite()
const rectSchema = z.object({ x: integer, y: integer, width: integer.positive(), height: integer.positive() })
const featherSchema = z.object({ top: z.number().min(0).max(50), right: z.number().min(0).max(50), bottom: z.number().min(0).max(50), left: z.number().min(0).max(50) })
const blockSchema = rectSchema.extend({
  id: z.string().min(1), hasImage: z.boolean(), hasCandidate: z.boolean(), feather: featherSchema,
  jobId: z.string().optional(), jobRevision: integer.optional(),
})
const workspaceSchema = z.object({
  schemaVersion: integer, id: z.string().min(1), mapId: z.string().min(1), sourceVersion: z.string().min(1),
  sourceMap: mapSchema, revision: integer.nonnegative(),
  // 大图会自动细分：4/8/12 之外还可能是 16、20… 直到 128。
  split: z.number().int().min(4).max(128).refine((n) => n % 4 === 0, '分块数必须是 4 的倍数'),
  overlapX: z.number().min(0).max(50), overlapY: z.number().min(0).max(50),
  blocks: z.array(blockSchema).max(128), applied: z.boolean().optional(),
})
const previewSchema = z.object({
  imageDataURL: z.string(), bounds: rectSchema, newCells: integer.nonnegative(), uniqueTiles: integer.nonnegative(),
  requiredTilesets: integer.nonnegative(), canApply: z.boolean(), warning: z.string(),
})
const framesSchema = z.object({ base: z.string().min(1), mask: z.string().min(1), width: integer.positive(), height: integer.positive() })
export const parseMapStitch = (value: unknown): MapStitchWorkspace => workspaceSchema.parse(value) as MapStitchWorkspace
export const parseMapStitchPreview = (value: unknown): MapStitchPreview => previewSchema.parse(value)
export const parseMapStitchFrames = (value: unknown): MapStitchFrames => framesSchema.parse(value)

export interface MapStitchPlatform {
  getMapStitch(mapId: string): Promise<MapStitchWorkspace | null>
  createMapStitch(source: GameMap, centerPNG: string, split: number, overlapX: number, overlapY: number): Promise<MapStitchWorkspace>
  updateMapStitch(mapId: string, workspaceId: string, expectedRevision: number, update: MapStitchUpdate): Promise<MapStitchWorkspace>
  previewMapStitch(mapId: string, workspaceId: string, expectedRevision: number, candidateBlockId: string): Promise<MapStitchPreview>
  getMapStitchTemplate(mapId: string, workspaceId: string, expectedRevision: number, blockId: string): Promise<MapStitchFrames>
  applyMapStitch(mapId: string, workspaceId: string, expectedRevision: number): Promise<GameMap>
  resetMapStitch(mapId: string, workspaceId: string, expectedRevision: number): Promise<void>
}
