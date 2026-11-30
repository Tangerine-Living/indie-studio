import { describe, expect, it } from 'vitest'
import {
  parseAIJob,
  parseAIJobs,
  parseAISettings,
  parseBootstrap,
  parseEditorSettings,
  parseMap,
  parseMaps,
  parseQuest,
  parseQuests,
  parseUpdateSettings,
  parseUpdateStatus,
  projectSchema,
  questSchema,
} from './schema'

const goProject = {
  schemaVersion: 1,
  id: 'abc123',
  name: '我的小镇',
  createdAt: '2026-11-21T00:00:00Z',
  updatedAt: '2026-11-21T01:00:00Z',
  engine: 'godot',
  settings: {
    tileSize: 32,
    defaultPaletteId: 'default',
    pixelScale: 4,
    uiLanguage: 'zh-CN',
    styleGuide: {
      perspective: '3/4-topdown-orthographic',
      outline: '1px-dark',
      light: 'top-left',
      maxColors: 16,
    },
  },
  members: [{ id: 'm1', name: '我', role: '独立开发者' }],
  milestones: [],
}

describe('project schema', () => {
  it('parses a backend-shaped project', () => {
    const project = projectSchema.parse(goProject)
    expect(project.name).toBe('我的小镇')
    expect(project.settings.tileSize).toBe(32)
    expect(project.members[0]?.name).toBe('我')
  })

  it.each([undefined, 'hd2d', 'future-style'])('round-trips optional style identity %s without stripping it', (styleId) => {
    const input = { ...goProject, settings: { ...goProject.settings, styleGuide: { ...goProject.settings.styleGuide, ...(styleId === undefined ? {} : { styleId }) } } }
    const guide = projectSchema.parse(JSON.parse(JSON.stringify(projectSchema.parse(input)))).settings.styleGuide
    expect(guide).toMatchObject(styleId === undefined ? {} : { styleId })
    if (styleId === undefined) expect(guide).not.toHaveProperty('styleId')
  })

  it('tolerates null slices from hand-edited JSON', () => {
    const project = projectSchema.parse({
      ...goProject,
      members: null,
      milestones: null,
    })
    expect(project.members).toEqual([])
    expect(project.milestones).toEqual([])
  })

  it('falls back on unknown enums instead of breaking the project', () => {
    const project = projectSchema.parse({ ...goProject, engine: 'unity' })
    expect(project.engine).toBe('godot')
  })
})

const goQuest = {
  schemaVersion: 1,
  id: 'q1',
  title: '杂货铺外观',
  type: 'asset',
  status: 'doing',
  priority: 'high',
  assignee: 'm1',
  dueAt: '2026-12-01',
  brief: {
    assetType: 'building',
    tileSize: 32,
    paletteId: 'default',
    style: '3/4 俯视',
    references: [],
    prompt: '杂货铺',
  },
  acceptance: ['三层以下'],
  links: { assetIds: [], mapIds: [], urls: [] },
  comments: [],
  createdAt: '2026-11-21T00:00:00Z',
  updatedAt: '2026-11-21T00:00:00Z',
}

describe('quest schema', () => {
  it('parses a quest and keeps its brief', () => {
    const quest = parseQuest(goQuest)
    expect(quest.status).toBe('doing')
    expect(quest.brief.assetType).toBe('building')
    expect(quest.acceptance).toHaveLength(1)
  })

  it('defaults missing collections', () => {
    const quest = questSchema.parse({
      ...goQuest,
      acceptance: null,
      comments: null,
      links: null,
      brief: null,
    })
    expect(quest.acceptance).toEqual([])
    expect(quest.comments).toEqual([])
    expect(quest.links.assetIds).toEqual([])
    expect(quest.brief.tileSize).toBe(32)
  })

  it('normalises unknown statuses', () => {
    const quest = parseQuest({ ...goQuest, status: 'blocked', priority: 'urgent' })
    expect(quest.status).toBe('todo')
    expect(quest.priority).toBe('medium')
  })

  it('parses a list', () => {
    expect(parseQuests([goQuest, { ...goQuest, id: 'q2' }])).toHaveLength(2)
  })
})

const goMap = {
  schemaVersion: 1,
  id: 'map1',
  name: '小镇广场',
  tileSize: 32,
  width: 40,
  height: 30,
  tilesets: [{ id: 'ts1', assetId: 'a1', tileSize: 32, columns: 8, tileCount: 64 }],
  layers: [
    {
      id: 'ground',
      name: '地面',
      type: 'ground',
      elevation: 0,
      visible: true,
      opacity: 1,
      autotile: { set: 0, base: 0, mode: '47' },
      tiles: [{ x: 1, y: 2, set: 0, tile: 5, flipH: true }],
    },
  ],
  objects: [
    {
      id: 'o1',
      name: '出生点',
      kind: 'spawn',
      x: 4,
      y: 6,
      w: 1,
      h: 1,
      elevation: 0,
      ySort: true,
      roofFade: false,
      solid: false,
      properties: { team: 'player' },
    },
  ],
  settings: { ySort: true, roofFade: true, heightStep: 16, ambient: '#8090a0' },
  createdAt: '2026-11-21T00:00:00Z',
  updatedAt: '2026-11-21T01:00:00Z',
}

describe('map schema', () => {
  it('parses a backend-shaped map', () => {
    const map = parseMap(goMap)
    expect(map.name).toBe('小镇广场')
    expect(map.layers[0]?.autotile?.mode).toBe('47')
    expect(map.layers[0]?.tiles[0]?.flipH).toBe(true)
    expect(map.objects[0]?.properties).toEqual({ team: 'player' })
    expect(map.settings.heightStep).toBe(16)
  })

  it('defaults missing collections and settings', () => {
    const map = parseMap({ ...goMap, layers: null, objects: null, tilesets: null, settings: null })
    expect(map.layers).toEqual([])
    expect(map.objects).toEqual([])
    expect(map.tilesets).toEqual([])
    expect(map.settings).toMatchObject({ ySort: true, roofFade: true, heightStep: 16 })
  })

  it('normalises unknown layer and object types', () => {
    const map = parseMap({
      ...goMap,
      layers: [{ ...goMap.layers[0], type: 'water' }],
      objects: [{ ...goMap.objects[0], kind: 'boss' }],
    })
    expect(map.layers[0]?.type).toBe('ground')
    expect(map.objects[0]?.kind).toBe('prop')
  })

  it('parses map summaries without layers', () => {
    const summaries = parseMaps([
      { id: 'map1', name: '小镇广场', tileSize: 32, width: 40, height: 30, updatedAt: '2026-11-21T01:00:00Z' },
      { name: '无标题' },
    ])
    expect(summaries).toHaveLength(2)
    expect(summaries[0]?.name).toBe('小镇广场')
    expect(summaries[1]?.name).toBe('无标题')
    expect(summaries[1]?.tileSize).toBe(32)
  })
})

describe('update schema', () => {
  it('defaults a missing or invalid updater config', () => {
    const settings = parseUpdateSettings({ channel: 'nightly', manifestUrl: null })
    expect(settings.channel).toBe('stable')
    expect(settings.autoCheck).toBe(true)
    expect(settings).not.toHaveProperty('manifestUrl')

    // 旧的 beta 通道被迁移到 dev。
    expect(parseUpdateSettings({ channel: 'beta' }).channel).toBe('dev')
  })

  it('parses a check result and tolerates missing download fields', () => {
    const status = parseUpdateStatus({
      currentVersion: '0.9.0',
      available: false,
      channel: 'beta',
      checkedAt: '2026-11-22T00:00:00Z',
      message: '已是最新版本',
    })
    expect(status.channel).toBe('dev')
    expect(status.available).toBe(false)
    expect(status.downloadUrl).toBeUndefined()
  })
})

const goAIJob = {
  id: 'job-1',
  provider: 'comfyui',
  state: 'running',
  progress: 42,
  stage: '采样中',
  model: 'sd15-checkpoint.safetensors',
  prompt: '把右侧海岸延伸出去',
  negativePrompt: '文字, 黑边',
  width: 2048,
  height: 1536,
  count: 1,
  seed: 11,
  assetType: 'tile',
  name: '海岸扩边',
  images: [],
  createdAt: '2026-11-28T10:00:00Z',
  updatedAt: '2026-11-28T10:01:00Z',
}

describe('AI settings edit interface migration', () => {
  it.each([
    [{}, 'shared'],
    [{ editModel: 'different-model' }, 'shared'],
    [{ editBaseUrl: 'https://edit.example.com/v1' }, 'own'],
    [{ editHasKey: true }, 'own'],
    [{ editProvider: 'shared', editBaseUrl: 'https://edit.example.com/v1', editHasKey: true }, 'shared'],
    [{ editProvider: 'own' }, 'own'],
  ])('resolves legacy and explicit edit modes: %j', (openai, expected) => {
    expect(parseAISettings({ openai }).openai.editProvider).toBe(expected)
  })
})

describe('AI job schema', () => {
  it('keeps model, map directions and stitch correlation', () => {
    const job = parseAIJob({
      ...goAIJob,
      mapId: 'map-coast',
      mapPurpose: 'stitch',
      mapTop: 128,
      mapRight: 256,
      mapBottom: 64,
      mapLeft: 512,
      stitchWorkspaceId: 'ws-coast-1',
      stitchBlockId: 'block-east-2',
      stitchRevision: 7,
    })
    expect(job.model).toBe('sd15-checkpoint.safetensors')
    expect(job.mapId).toBe('map-coast')
    expect(job.mapPurpose).toBe('stitch')
    expect([job.mapTop, job.mapRight, job.mapBottom, job.mapLeft]).toEqual([128, 256, 64, 512])
    expect(job.stitchWorkspaceId).toBe('ws-coast-1')
    expect(job.stitchBlockId).toBe('block-east-2')
    expect(job.stitchRevision).toBe(7)
  })

  it('round-trips nonzero outpaint edges through a job list', () => {
    const [job] = parseAIJobs([
      {
        ...goAIJob,
        mapId: 'map-coast',
        mapPurpose: 'outpaint',
        mapTop: 1,
        mapRight: 2,
        mapBottom: 4,
        mapLeft: 8,
      },
    ])
    expect(job!.mapPurpose).toBe('outpaint')
    expect([job!.mapTop, job!.mapRight, job!.mapBottom, job!.mapLeft]).toEqual([1, 2, 4, 8])
  })

  it('leaves legacy missing context empty instead of guessing directions', () => {
    const job = parseAIJob({ ...goAIJob, model: undefined })
    expect(job.model).toBeUndefined()
    expect(job.mapId).toBeUndefined()
    expect(job.mapPurpose).toBeUndefined()
    expect(job.mapTop).toBeUndefined()
    expect(job.mapRight).toBeUndefined()
    expect(job.mapBottom).toBeUndefined()
    expect(job.mapLeft).toBeUndefined()
    expect(job.stitchWorkspaceId).toBeUndefined()
    expect(job.stitchBlockId).toBeUndefined()
    expect(job.stitchRevision).toBeUndefined()

    // 未知的枚举不会变成 'outpaint' 或 0，只会被丢弃。
    const unknown = parseAIJob({ ...goAIJob, mapPurpose: 'mystery', mapTop: 'north' })
    expect(unknown.mapPurpose).toBeUndefined()
    expect(unknown.mapTop).toBeUndefined()
  })
})

describe('bootstrap schema', () => {
  it('accepts a missing session and null recent', () => {
    const boot = parseBootstrap({
      info: {
        name: 'PixelBench',
        version: '0.1.0-dev',
        platform: 'windows',
        logPath: 'C:\\logs',
        mode: 'desktop',
      },
      recent: null,
      session: null,
    })
    expect(boot.session).toBeNull()
    expect(boot.recent).toEqual([])
    expect(boot.info.mode).toBe('desktop')
  })

  it('parses a session', () => {
    const boot = parseBootstrap({
      info: { name: 'PixelBench', version: '0.1.0-dev', platform: 'windows', logPath: '', mode: 'desktop' },
      recent: [],
      session: { path: 'C:\\project', project: goProject },
    })
    expect(boot.session?.path).toBe('C:\\project')
    expect(boot.session?.project.id).toBe('abc123')
  })
})

describe('editor settings schema', () => {
  it('fills defaults for older configs missing the generation fields', () => {
    const settings = parseEditorSettings({
      showGrid: false,
      openMode: 'actual',
      shortcuts: { 'tool.pencil': 'q' },
    })
    expect(settings.showGrid).toBe(false)
    expect(settings.openMode).toBe('actual')
    expect(settings.shortcuts).toEqual({ 'tool.pencil': 'q' })
    expect(settings.confirmDeleteJob).toBe(true)
    expect(settings.stitchOverlap).toBe(15)
    expect(settings.stitchFeather).toBe(10)
    expect(settings.stitchProvider).toBe('')
  })

  it('keeps explicit generation values', () => {
    const settings = parseEditorSettings({
      showGrid: true,
      openMode: 'fit',
      confirmDeleteJob: false,
      stitchOverlap: 40,
      stitchFeather: 5,
      stitchProvider: 'openai',
    })
    expect(settings.confirmDeleteJob).toBe(false)
    expect(settings.stitchOverlap).toBe(40)
    expect(settings.stitchFeather).toBe(5)
    expect(settings.stitchProvider).toBe('openai')
  })

  it('falls back on invalid generation values', () => {
    const settings = parseEditorSettings({
      confirmDeleteJob: 'nope',
      stitchOverlap: 'wide',
      stitchFeather: null,
      stitchProvider: 'aws',
    })
    expect(settings.confirmDeleteJob).toBe(true)
    expect(settings.stitchOverlap).toBe(15)
    expect(settings.stitchFeather).toBe(10)
    expect(settings.stitchProvider).toBe('')
  })
})