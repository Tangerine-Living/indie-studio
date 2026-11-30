/**
 * 演示项目的种子数据：城镇广场模板、其地图、表格与素材，
 * 让浏览器预览始终有东西可打开。
 */
import type {
  Asset,
  CreateOptions,
  DataTable,
  Entity,
  GameMap,
  MapLayer,
  MapTile,
  Palette,
  Project,
  Quest,
  QuestBrief,
  TableColumn,
} from '../../domain/types'
import { newID, nowISO } from '../../lib/utils'
import type { MockProjectRecord } from './model'
import { DEFAULT_NEGATIVE_PROMPT } from '../../domain/types'
import {
  clone,
  hashString,
} from './model'

export const PALETTE_COLORS = [
  '#0f1b2a',
  '#1e2f45',
  '#2f4b5e',
  '#3e6b5a',
  '#4f8f4a',
  '#6fae5f',
  '#8ccf6f',
  '#b8e986',
  '#f2e6c9',
  '#e8c07a',
  '#d98f4a',
  '#b85c38',
  '#c94f4f',
  '#f2b84b',
  '#6ec6e8',
  '#f4f4f4',
]

export function baseBrief(project: Project, overrides: Partial<QuestBrief> = {}): QuestBrief {
  return {
    assetType: 'sprite',
    tileSize: project.settings.tileSize,
    paletteId: project.settings.defaultPaletteId,
    style: '3/4 俯视，1px 深色描边，右上受光',
    references: [],
    prompt: '',
    ...overrides,
  }
}

export function makeQuest(
  project: Project,
  input: {
    title: string
    type: Quest['type']
    status: Quest['status']
    priority: Quest['priority']
    description?: string
    dueAt?: string
    brief?: Partial<QuestBrief>
    acceptance?: string[]
    assetIds?: string[]
    createdAt?: string
  },
): Quest {
  const now = nowISO()
  return {
    schemaVersion: 1,
    id: newID(),
    title: input.title,
    type: input.type,
    status: input.status,
    priority: input.priority,
    assignee: project.members[0]?.id ?? 'm1',
    dueAt: input.dueAt,
    description: input.description,
    brief: baseBrief(project, input.brief),
    acceptance: input.acceptance ?? [],
    links: { assetIds: input.assetIds ?? [], mapIds: [], urls: [] },
    comments: [],
    createdAt: input.createdAt ?? now,
    updatedAt: input.createdAt ?? now,
  }
}

export const ATLAS_TILES = [
  '#4f8f4a', '#6fae5f', '#d98f4a', '#8b99ab',
  '#3e6b8a', '#e8c07a', '#7a7f86', '#b04e3e',
  '#3e5a7a', '#8a5a36', '#5c3a24', '#2f5b3e',
  '#3e6b4a', '#f2b84b', '#78543a', '#0f1b2a',
]

/** 一个与 internal/project/seed.go 对应的 4×4 演示图集。 */
export function tileAtlasSVG(): string {
  const tile = 32
  const parts = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="128" height="128" viewBox="0 0 128 128" shape-rendering="crispEdges">`,
  ]
  for (let index = 0; index < ATLAS_TILES.length; index += 1) {
    const x = (index % 4) * tile
    const y = Math.trunc(index / 4) * tile
    const fill = ATLAS_TILES[index]!
    parts.push(`<rect x="${x}" y="${y}" width="${tile}" height="${tile}" fill="${fill}"/>`)
    for (let py = 0; py < tile; py += 4) {
      for (let px = 0; px < tile; px += 4) {
        if ((px * 7 + py * 13 + index * 5) % 19 === 0) {
          parts.push(
            `<rect x="${x + px}" y="${y + py}" width="4" height="4" fill="#000" opacity="0.08"/>`,
          )
        }
      }
    }
    if (index === 3 || index === 6) {
      for (let py = 0; py < tile; py += 8) {
        parts.push(`<rect x="${x}" y="${y + py}" width="${tile}" height="1" fill="#2f4b5e" opacity="0.6"/>`)
      }
    }
    if (index === 4) {
      for (let py = 4; py < tile; py += 9) {
        parts.push(`<rect x="${x + 3}" y="${y + py}" width="${tile - 6}" height="2" fill="#6ea8c8" opacity="0.7"/>`)
      }
    }
    if (index === 7 || index === 8) {
      for (let py = 0; py < tile; py += 6) {
        parts.push(`<rect x="${x}" y="${y + py}" width="${tile}" height="1" fill="#000" opacity="0.16"/>`)
      }
    }
    if (index === 9) {
      for (let px = 0; px < tile; px += 8) {
        parts.push(`<rect x="${x + px}" y="${y}" width="1" height="${tile}" fill="#000" opacity="0.2"/>`)
      }
    }
    if (index === 10) {
      parts.push(`<rect x="${x + 3}" y="${y + 3}" width="${tile - 6}" height="${tile - 6}" fill="#8a5a36"/>`)
      parts.push(`<rect x="${x + 19}" y="${y + 16}" width="3" height="3" fill="#f2d878"/>`)
    }
    if (index === 11) {
      parts.push(`<rect x="${x + 14}" y="${y + 20}" width="4" height="10" fill="#78543a"/>`)
      parts.push(`<circle cx="${x + 16}" cy="${y + 12}" r="10" fill="#2f5b3e"/>`)
    }
    if (index === 12) {
      parts.push(`<circle cx="${x + 16}" cy="${y + 18}" r="10" fill="#3e6b4a"/>`)
    }
    if (index === 13) {
      parts.push(`<rect x="${x + 6}" y="${y + 6}" width="3" height="3" fill="#f2b84b"/>`)
      parts.push(`<rect x="${x + 20}" y="${y + 18}" width="3" height="3" fill="#f2e6c9"/>`)
    }
    if (index === 14) {
      parts.push(`<rect x="${x}" y="${y + 12}" width="${tile}" height="3" fill="#78543a"/>`)
      parts.push(`<rect x="${x + 12}" y="${y}" width="3" height="${tile}" fill="#78543a"/>`)
    }
  }
  parts.push('</svg>')
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(parts.join(''))}`
}

export function townMapTiles(width: number, height: number): MapLayer[] {
  const grid = new Map<string, MapTile>()
  const put = (x: number, y: number, tile: number) => {
    grid.set(`${x},${y}`, { x, y, set: 0, tile })
  }
  for (let y = 0; y < height; y += 1) {
    for (let x = 0; x < width; x += 1) put(x, y, 0)
  }
  const rect = (x0: number, y0: number, x1: number, y1: number, tile: number) => {
    for (let y = y0; y <= y1; y += 1) {
      for (let x = x0; x <= x1; x += 1) put(x, y, tile)
    }
  }
  rect(12, 9, 27, 20, 3)
  rect(19, 0, 20, height - 1, 2)
  rect(0, 15, width - 1, 16, 2)
  rect(3, 3, 9, 8, 5)
  rect(4, 4, 8, 7, 4)
  put(1, 1, 1)
  put(30, 4, 1)
  put(34, 22, 1)

  const ground = [...grid.values()].sort((a, b) => a.y - b.y || a.x - b.x)
  const decoration: MapTile[] = []
  for (const [x, y] of [[1, 3], [2, 20], [36, 6], [37, 25], [10, 26], [30, 27]]) {
    decoration.push({ x, y, set: 0, tile: 11 })
  }
  for (const [x, y] of [[14, 7], [25, 6], [11, 22], [28, 22], [33, 12]]) {
    decoration.push({ x, y, set: 0, tile: 12 })
  }
  for (const [x, y] of [[11, 10], [28, 10], [11, 19], [28, 19], [16, 6], [23, 23]]) {
    decoration.push({ x, y, set: 0, tile: 13 })
  }

  const building: MapTile[] = []
  const roof: MapTile[] = []
  for (let x = 23; x <= 28; x += 1) {
    roof.push({ x, y: 8, set: 0, tile: 7 }, { x, y: 9, set: 0, tile: 7 })
    building.push({ x, y: 10, set: 0, tile: 9 }, { x, y: 11, set: 0, tile: 9 })
  }
  building.push({ x: 25, y: 11, set: 0, tile: 10 })

  const collision: MapTile[] = []
  for (let y = 3; y <= 8; y += 1) {
    for (let x = 3; x <= 9; x += 1) collision.push({ x, y, set: 0, tile: 0 })
  }
  for (let y = 8; y <= 11; y += 1) {
    for (let x = 23; x <= 28; x += 1) collision.push({ x, y, set: 0, tile: 0 })
  }

  return [
    { id: 'ground', name: '地面', type: 'ground', elevation: 0, visible: true, opacity: 1, tiles: ground },
    { id: 'decoration', name: '装饰', type: 'decoration', elevation: 0, visible: true, opacity: 1, tiles: decoration },
    { id: 'building', name: '建筑', type: 'building', elevation: 0, visible: true, opacity: 1, tiles: building },
    { id: 'roof', name: '屋顶', type: 'roof', elevation: 0, visible: true, opacity: 1, tiles: roof },
    { id: 'objects', name: '对象', type: 'object', elevation: 0, visible: true, opacity: 1, tiles: [] },
    { id: 'collision', name: '碰撞', type: 'collision', elevation: 0, visible: true, opacity: 0.5, tiles: collision },
  ]
}

export function makeTownMap(project: Project, atlasId: string): GameMap {
  const now = nowISO()
  return {
    schemaVersion: 1,
    id: newID(),
    name: '小镇广场',
    tileSize: project.settings.tileSize,
    width: 40,
    height: 30,
    tilesets: [
      {
        id: 'town-atlas',
        assetId: atlasId,
        tileSize: project.settings.tileSize,
        columns: 4,
        tileCount: 16,
      },
    ],
    layers: townMapTiles(40, 30),
    objects: [
      { id: newID(), name: '玩家出生点', kind: 'spawn', x: 19.5, y: 16.5, w: 1, h: 1, elevation: 0, ySort: true, roofFade: false, solid: false, color: '#6ec6e8' },
      { id: newID(), name: '面包师', kind: 'npc', x: 16, y: 12.5, w: 1, h: 1, elevation: 0, ySort: true, roofFade: false, solid: true, color: '#f2b84b', properties: { dialog: '今天的面包刚出炉。' } },
      { id: newID(), name: '宝箱', kind: 'chest', x: 26, y: 18, w: 1, h: 1, elevation: 0, ySort: true, roofFade: false, solid: true, color: '#d98f4a', properties: { item: '铜币' } },
      { id: newID(), name: '广场入口', kind: 'trigger', x: 19, y: 28, w: 2, h: 1, elevation: 0, ySort: false, roofFade: false, solid: false, color: '#8ccf6f', properties: { event: 'enter-square' } },
    ],
    settings: { ySort: true, roofFade: true, heightStep: 16, ambient: '#8090a0' },
    createdAt: now,
    updatedAt: now,
  }
}

export function makeDemoTables(): DataTable[] {
  const now = nowISO()
  const col = (
    name: string,
    key: string,
    type: TableColumn['type'],
    extra: Partial<TableColumn> = {},
  ): TableColumn => ({ id: newID(), name, key, type, required: false, options: [], ...extra })
  const row = (values: Record<string, string | number | boolean>) => ({ id: newID(), values })

  const itemName = col('名称', 'name', 'text', { required: true })
  const itemKind = col('类型', 'kind', 'enum', { required: true, options: ['消耗品', '装备', '材料'] })
  const itemPrice = col('售价', 'price', 'int', { min: 0 })
  const itemStack = col('堆叠上限', 'stack', 'int', { min: 1 })
  const itemSellable = col('可出售', 'sellable', 'bool')
  const items: DataTable = {
    schemaVersion: 1,
    id: newID(),
    name: '物品',
    key: 'items',
    note: '背包里的每件东西都在这里。掉落表通过引用指向本表的行。',
    columns: [itemName, itemKind, itemPrice, itemStack, itemSellable],
    rows: [
      row({ [itemName.id]: '苹果', [itemKind.id]: '消耗品', [itemPrice.id]: 12, [itemStack.id]: 99, [itemSellable.id]: true }),
      row({ [itemName.id]: '面包', [itemKind.id]: '消耗品', [itemPrice.id]: 8, [itemStack.id]: 99, [itemSellable.id]: true }),
      row({ [itemName.id]: '铁剑', [itemKind.id]: '装备', [itemPrice.id]: 320, [itemStack.id]: 1, [itemSellable.id]: true }),
      row({ [itemName.id]: '旧地图', [itemKind.id]: '材料', [itemPrice.id]: 60, [itemStack.id]: 1, [itemSellable.id]: false }),
    ],
    createdAt: now,
    updatedAt: now,
  }

  const skillName = col('名称', 'name', 'text', { required: true })
  const skillKind = col('类型', 'kind', 'enum', { required: true, options: ['攻击', '辅助', '被动'] })
  const skillCooldown = col('冷却（秒）', 'cooldown', 'number', { min: 0 })
  const skillCost = col('消耗', 'cost', 'int', { min: 0 })
  const skillNote = col('说明', 'note', 'text')
  const skills: DataTable = {
    schemaVersion: 1,
    id: newID(),
    name: '技能',
    key: 'skills',
    note: '战斗与探索技能。冷却可以是小数，消耗按整数计算。',
    columns: [skillName, skillKind, skillCooldown, skillCost, skillNote],
    rows: [
      row({ [skillName.id]: '挥砍', [skillKind.id]: '攻击', [skillCooldown.id]: 0.8, [skillCost.id]: 0, [skillNote.id]: '向前方挥出一击，命中后短暂硬直。' }),
      row({ [skillName.id]: '突刺', [skillKind.id]: '攻击', [skillCooldown.id]: 2.5, [skillCost.id]: 6, [skillNote.id]: '向前突进两格，可以穿过低矮障碍。' }),
      row({ [skillName.id]: '回复术', [skillKind.id]: '辅助', [skillCooldown.id]: 8, [skillCost.id]: 12, [skillNote.id]: '恢复少量生命，对友方也生效。' }),
      row({ [skillName.id]: '疾行', [skillKind.id]: '被动', [skillCooldown.id]: 0, [skillCost.id]: 0, [skillNote.id]: '脱离战斗时移动速度提高 20%。' }),
    ],
    createdAt: now,
    updatedAt: now,
  }

  const enemyName = col('名称', 'name', 'text', { required: true })
  const enemyHP = col('生命', 'hp', 'int', { min: 1 })
  const enemyAttack = col('攻击', 'attack', 'int', { min: 0 })
  const enemySpeed = col('速度', 'speed', 'number', { min: 0, max: 10 })
  const enemyDrop = col('掉落', 'drop', 'ref', { refTableId: items.id })
  const enemies: DataTable = {
    schemaVersion: 1,
    id: newID(),
    name: '敌人',
    key: 'enemies',
    note: '镇外会遇到的敌人。掉落引用「物品」表的行，删掉那一行后这里会报错。',
    columns: [enemyName, enemyHP, enemyAttack, enemySpeed, enemyDrop],
    rows: [
      row({ [enemyName.id]: '野狗', [enemyHP.id]: 30, [enemyAttack.id]: 4, [enemySpeed.id]: 6, [enemyDrop.id]: items.rows[1]!.id }),
      row({ [enemyName.id]: '盗贼', [enemyHP.id]: 60, [enemyAttack.id]: 7, [enemySpeed.id]: 7, [enemyDrop.id]: items.rows[0]!.id }),
      row({ [enemyName.id]: '骷髅兵', [enemyHP.id]: 90, [enemyAttack.id]: 6, [enemySpeed.id]: 3, [enemyDrop.id]: items.rows[2]!.id }),
    ],
    createdAt: now,
    updatedAt: now,
  }
  return [items, skills, enemies]
}

export function makeProjectRecord(root: string, name: string, opts: CreateOptions): MockProjectRecord {
  const now = nowISO()
  const project: Project = {
    schemaVersion: 1,
    id: newID(),
    name,
    createdAt: now,
    updatedAt: now,
    engine: opts.engine,
    stage: 'prototype',
    settings: {
      tileSize: opts.tileSize,
      defaultPaletteId: 'default',
      pixelScale: 4,
      uiLanguage: 'zh-CN',
      template: opts.template,
      styleGuide: {
        perspective: '3/4-topdown-orthographic',
        outline: '1px-dark',
        light: 'top-left',
        maxColors: 16,
        negativePrompt: DEFAULT_NEGATIVE_PROMPT,
        stylePrompt: '',
      },
    },
    members: [{ id: 'm1', name: '我', role: '独立开发者' }],
    milestones: opts.template === 'town-square'
      ? [
          { id: 'ms1', title: '可玩 Demo', dueAt: '2027-02-01', done: false },
          { id: 'ms2', title: '商店页面', dueAt: '2027-06-01', done: false },
        ]
      : [],
  }

  const palette: Palette = {
    schemaVersion: 1,
    id: 'default',
    name: '默认调色板',
    colors: [...PALETTE_COLORS],
    source: 'builtin',
    locked: false,
  }

  // 空白项目像 Go 后端一样，只附带脚手架与色板。
  if (opts.template === 'blank') {
    return {
      session: { path: root, project },
      quests: [],
      entities: [],
      tables: [],
      assets: [],
      maps: [],
      palettes: [palette],
    }
  }

  const grass: Asset = {
    schemaVersion: 1,
    id: newID(),
    name: '草地占位图',
    type: 'tile',
    tags: ['占位', '草地'],
    status: 'approved',
    dimensions: { w: 32, h: 32 },
    pivot: { x: 16, y: 16 },
    paletteId: 'default',
    questIds: [],
    license: 'original',
    source: { kind: 'procedural', provider: 'seed' },
    currentVersion: '0001',
    versions: [
      {
        id: '0001',
        createdAt: now,
        hash: hashString(name + 'grass').toString(16).padStart(8, '0').repeat(4),
        metaFile: 'versions/0001/meta.json',
        size: 2048,
      },
    ],
    createdAt: now,
    updatedAt: now,
  }

  // 一张真实的 1024px 图集，让浏览器 mock 能在真实
  // 像素上演练切片：检测、切割与图集现在都在客户端运行。
  const sampleSheet: Asset = {
    ...clone(grass),
    id: newID(),
    name: '样张地块（1024）',
    type: 'tile',
    tags: ['样例'],
    status: 'draft',
    dimensions: { w: 1024, h: 1024 },
    pivot: { x: 512, y: 1023 },
    license: 'imported',
    source: { kind: 'imported' },
  }

  const atlas: Asset = {
    ...clone(grass),
    id: newID(),
    name: '小镇瓦片图集',
    type: 'tile',
    tags: ['瓦片', '示例'],
    status: 'approved',
    dimensions: { w: 128, h: 128 },
    pivot: { x: 64, y: 64 },
    source: { kind: 'procedural', provider: 'seed' },
    createdAt: now,
    updatedAt: now,
  }

  const shop: Asset = {
    ...clone(grass),
    id: newID(),
    name: '杂货铺（草稿）',
    type: 'building',
    tags: ['城镇', '商铺'],
    status: 'draft',
    dimensions: { w: 128, h: 160 },
    pivot: { x: 64, y: 152 },
    source: { kind: 'generated', provider: 'mock', workflow: 'building-v1' },
    currentVersion: undefined,
    versions: [],
    createdAt: now,
    updatedAt: now,
  }

  const traveler: Asset = {
    ...clone(grass),
    id: newID(),
    name: '旅行者（草稿）',
    type: 'sprite',
    tags: ['角色', '四方向'],
    status: 'review',
    dimensions: { w: 32, h: 32 },
    pivot: { x: 16, y: 30 },
    animation: { fps: 8, loop: true, tags: ['idle', 'walk'] },
    createdAt: now,
    updatedAt: now,
  }

  const icon: Asset = {
    ...clone(grass),
    id: newID(),
    name: '背包图标',
    type: 'ui',
    tags: ['界面', '图标'],
    status: 'approved',
    dimensions: { w: 16, h: 16 },
    pivot: { x: 8, y: 8 },
    createdAt: now,
    updatedAt: now,
  }

  const barrel: Asset = {
    ...clone(grass),
    id: newID(),
    name: '木桶',
    type: 'prop',
    tags: ['道具', '室外'],
    status: 'approved',
    dimensions: { w: 16, h: 16 },
    pivot: { x: 8, y: 14 },
    createdAt: now,
    updatedAt: now,
  }

  const quests: Quest[] = [
    makeQuest(project, {
      title: '创建第一张角色素材',
      type: 'asset',
      status: 'todo',
      priority: 'high',
      description: '用生成台做出第一个四方向行走的角色，并走完像素完美后处理。',
      dueAt: '2026-12-05',
      brief: {
        assetType: 'sprite',
        prompt: '一个背着布包的旅行者，四方向行走循环，透明背景',
      },
      acceptance: ['四方向各 4 帧', '不超过 16 色', '在 32×32 网格内对齐'],
      assetIds: [traveler.id],
    }),
    makeQuest(project, {
      title: '草地瓦片 16 变体',
      type: 'asset',
      status: 'doing',
      priority: 'medium',
      description: '让地面不那么单调：草丛、花、碎石、泥土边缘。',
      dueAt: '2026-11-28',
      brief: { assetType: 'tile', prompt: '草地瓦片变体，可无缝拼接' },
      acceptance: ['16 种变体', '四边无缝', '与默认调色板一致'],
      assetIds: [grass.id],
    }),
    makeQuest(project, {
      title: '小镇广场贴图验收',
      type: 'asset',
      status: 'review',
      priority: 'high',
      description: '检查建筑、地面与道具的比例和描边是否统一。',
      dueAt: '2026-11-30',
      brief: { assetType: 'building', prompt: '小镇广场整体贴图' },
      acceptance: ['比例统一', '屋檐阴影方向一致'],
      assetIds: [grass.id, shop.id],
    }),
    makeQuest(project, {
      title: '主菜单图标像素化',
      type: 'design',
      status: 'backlog',
      priority: 'low',
      description: '开始 / 设置 / 退出三个图标，保持同一视觉语言。',
      brief: { assetType: 'ui', prompt: '像素风主菜单图标' },
      acceptance: ['三枚图标尺寸一致'],
      assetIds: [icon.id],
    }),
    makeQuest(project, {
      title: '导出第一版图集',
      type: 'code',
      status: 'done',
      priority: 'medium',
      description: '打包 PNG + JSON，确认 pivot 与动画标签可用。',
      acceptance: ['Godot 可导入', 'pivot 正确'],
      assetIds: [barrel.id],
    }),
  ]

  // 为种子数据接通任务与素材关系的两端。
  for (const quest of quests) {
    for (const asset of [grass, shop, traveler, icon, barrel]) {
      if (quest.links.assetIds.includes(asset.id) && !asset.questIds.includes(quest.id)) {
        asset.questIds.push(quest.id)
      }
    }
  }

  const map = makeTownMap(project, atlas.id)
  const squareQuest = quests.find((quest) => quest.title === '小镇广场贴图验收')
  if (squareQuest) squareQuest.links.mapIds = [map.id]

  const plaza: Entity = {
    schemaVersion: 1,
    id: newID(),
    kind: 'place',
    name: '小镇广场',
    status: 'stable',
    aliases: ['石铺广场'],
    summary: '小镇唯一的石铺广场，白天是集市，入夜只剩一盏路灯。',
    body: '广场铺着磨损的青石板，中间那圈颜色最深，是常年摆摊留下的痕迹。\n\n北侧是镇长家，东侧通往码头。节日时会在这里搭台，平时午后就只剩几条野狗和收摊的小贩。',
    tags: ['城镇', '集市'],
    fields: [
      { key: '人口', value: '约 400 人' },
      { key: '归属', value: '雾湾镇' },
    ],
    relations: [],
    assetIds: [atlas.id, grass.id],
    mapIds: [map.id],
    artPrompt: '',
    createdAt: now,
    updatedAt: now,
  }
  const wanderer: Entity = {
    schemaVersion: 1,
    id: newID(),
    kind: 'character',
    name: '旅人',
    status: 'draft',
    aliases: ['外乡人'],
    summary: '刚从北边来到小镇的年轻人，背着一只补过三次的布包。',
    body: '他不肯说自己的名字，只说要在这里等一个人。\n\n说话很少，付钱很准时。布包里除了干粮，还有一张被雨泡皱的地图。',
    tags: ['主角'],
    fields: [
      { key: '年龄', value: '二十出头' },
      { key: '随身物', value: '布包、旧地图' },
    ],
    relations: [{ entityId: plaza.id, label: '初到' }],
    assetIds: [traveler.id],
    mapIds: [],
    artPrompt: '',
    createdAt: now,
    updatedAt: now,
  }

  return {
    session: { path: root, project },
    quests,
    entities: [plaza, wanderer],
    tables: makeDemoTables(),
    assets: [grass, atlas, shop, traveler, icon, barrel, sampleSheet],
    maps: [map],
    palettes: [palette],
    thumbs: { [atlas.id]: tileAtlasSVG(), [sampleSheet.id]: '/demo/tileset-sheet.webp' },
    // 单个明确的 mock 原图 fixture，不代表旧素材拥有真实生成原图。
    nativeSources: {
      [shop.id]: {
        file: 'source/mock-native-fixture.svg',
        url: `data:image/svg+xml;charset=utf-8,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1280"><rect width="1024" height="1280" fill="#b85c38"/><text x="40" y="100" font-size="48">MOCK native fixture</text></svg>')}`,
        width: 1024,
        height: 1280,
        hash: 'mock-native-fixture-shop',
      },
    },
  }
}

/* -------------------------------------------------------------- 数据操作 */
