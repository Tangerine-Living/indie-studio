/**
 * 面向项目、任务、设定与表格的 mock 平台方法。基于共享上下文的普通函数，
 * 由 createMockPlatform 组合而成。
 */
import type { Platform } from '../types'
import type { MockContext } from './context'
import { AppError } from '../../lib/errors'
import { clone, currentRecord, joinPath, normalizeMockEntity, normalizeMockTable, normalizeRoot, recordKey, requireRecord, sortedRecent, touchRecent, validateName } from './model'
import type { Bootstrap, Quest } from '../../domain/types'
import { makeProjectRecord } from './demo'
import { tableIssues } from '../../domain/tables'
import { newID, nowISO, uniq } from '../../lib/utils'

export function projectMethods(ctx: MockContext): Partial<Platform> {
  return {
    async bootstrap(): Promise<Bootstrap> {
      const record = currentRecord(ctx.db)
      return {
        info: {
          name: 'Indie Studio',
          version: '0.1.0-dev',
          platform: 'browser',
          logPath: '',
          mode: 'browser',
        },
        recent: sortedRecent(ctx.db),
        session: record ? clone(record.session) : null,
      }
    },

    async listRecent() {
      return sortedRecent(ctx.db)
    },

    async createProject(opts) {
      const name = validateName(opts.name)
      const parent = normalizeRoot(opts.parentDir)
      if (!parent) throw new AppError('INVALID_PARENT', '请选择项目存放的父文件夹')
      const root = joinPath(parent, name)
      const key = recordKey(root)
      if (ctx.db.projects[key]) {
        throw new AppError('PROJECT_EXISTS', '同名项目已存在', root)
      }
      const record = makeProjectRecord(root, name, { ...opts, name })
      ctx.db.projects[key] = record
      ctx.db.current = key
      touchRecent(ctx.db, record)
      ctx.commit()
      return clone(record.session)
    },

    async openProject(path) {
      const key = recordKey(path)
      const record = ctx.db.projects[key]
      if (!record) {
        throw new AppError('PROJECT_NOT_FOUND', '该文件夹中没有 project.json', path)
      }
      ctx.db.current = key
      touchRecent(ctx.db, record)
      ctx.commit()
      return clone(record.session)
    },

    async closeProject() {
      ctx.db.current = null
      ctx.commit()
    },

    async getSession() {
      const record = currentRecord(ctx.db)
      return record ? clone(record.session) : null
    },

    async saveProject(project) {
      const record = requireRecord(ctx.db)
      const name = validateName(project.name)
      record.session = {
        path: record.session.path,
        project: { ...clone(project), name, updatedAt: nowISO() },
      }
      touchRecent(ctx.db, record)
      ctx.commit()
      return clone(record.session)
    },

    async listQuests() {
      const record = currentRecord(ctx.db)
      if (!record) return []
      return clone(
        [...record.quests].sort(
          (a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
        ),
      )
    },

    async saveQuest(quest) {
      const record = requireRecord(ctx.db)
      const title = quest.title.trim()
      if (!title) throw new AppError('INVALID_QUEST', '任务标题不能为空')
      const now = nowISO()
      const next: Quest = {
        ...clone(quest),
        schemaVersion: 1,
        id: quest.id || newID(),
        title,
        createdAt: quest.createdAt || now,
        updatedAt: now,
        acceptance: [...quest.acceptance],
        links: {
          assetIds: uniq([...quest.links.assetIds]),
          mapIds: uniq([...quest.links.mapIds]),
          urls: [...quest.links.urls],
        },
        comments: [...quest.comments],
      }
      const index = record.quests.findIndex((item) => item.id === next.id)
      if (index >= 0) record.quests[index] = next
      else record.quests.push(next)
      // 让素材清单与任务链接保持同步。
      for (const asset of record.assets) {
        const linked = next.links.assetIds.includes(asset.id)
        const has = asset.questIds.includes(next.id)
        if (linked && !has) asset.questIds.push(next.id)
        if (!linked && has) asset.questIds = asset.questIds.filter((id) => id !== next.id)
      }
      ctx.commit()
      return clone(next)
    },

    async deleteQuest(id) {
      const record = requireRecord(ctx.db)
      const before = record.quests.length
      record.quests = record.quests.filter((quest) => quest.id !== id)
      if (record.quests.length === before) {
        throw new AppError('QUEST_NOT_FOUND', '任务不存在')
      }
      for (const asset of record.assets) {
        asset.questIds = asset.questIds.filter((questId) => questId !== id)
      }
      ctx.commit()
    },

    async listEntities() {
      const record = currentRecord(ctx.db)
      if (!record) return []
      return clone(
        [...(record.entities ?? [])].sort(
          (a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
        ),
      )
    },

    async saveEntity(entity) {
      const record = requireRecord(ctx.db)
      const next = normalizeMockEntity(entity)
      record.entities ??= []
      const index = record.entities.findIndex((item) => item.id === next.id)
      if (index >= 0) record.entities[index] = next
      else record.entities.push(next)
      ctx.commit()
      return clone(next)
    },

    async deleteEntity(id) {
      const record = requireRecord(ctx.db)
      record.entities ??= []
      const before = record.entities.length
      record.entities = record.entities.filter((entity) => entity.id !== id)
      if (record.entities.length === before) {
        throw new AppError('ENTITY_NOT_FOUND', '设定不存在')
      }
      // 否则指向已删除条目的关联会在索引中悬空。
      for (const entity of record.entities) {
        entity.relations = entity.relations.filter((relation) => relation.entityId !== id)
      }
      ctx.commit()
    },

    async listTables() {
      const record = currentRecord(ctx.db)
      if (!record) return []
      return clone(
        [...(record.tables ?? [])].sort(
          (a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
        ),
      )
    },

    async saveTable(table) {
      const record = requireRecord(ctx.db)
      const next = normalizeMockTable(table)
      record.tables ??= []
      const conflict = record.tables.find((item) => item.id !== next.id && item.key === next.key)
      if (conflict) {
        throw new AppError(
          'TABLE_KEY_TAKEN',
          `表键「${next.key}」已被「${conflict.name}」使用`,
          '表键导出为一组文件，项目内必须唯一。',
        )
      }
      const index = record.tables.findIndex((item) => item.id === next.id)
      if (index >= 0) record.tables[index] = next
      else record.tables.push(next)
      ctx.commit()
      return clone(next)
    },

    async deleteTable(id) {
      const record = requireRecord(ctx.db)
      record.tables ??= []
      const target = record.tables.find((table) => table.id === id)
      if (!target) throw new AppError('TABLE_NOT_FOUND', '数值表不存在')
      const users = record.tables.filter(
        (table) =>
          table.id !== id &&
          table.columns.some((column) => column.type === 'ref' && column.refTableId === id),
      )
      if (users.length > 0) {
        throw new AppError(
          'TABLE_IN_USE',
          '这张表还被其他表引用，不能删除',
          `${users.map((table) => table.name).join('、')} 把它的行当作引用目标。先把这些列改成别的表。`,
        )
      }
      record.tables = record.tables.filter((table) => table.id !== id)
      ctx.commit()
    },

    async exportTable(id) {
      const record = requireRecord(ctx.db)
      const tables = record.tables ?? []
      const table = tables.find((item) => item.id === id)
      if (!table) throw new AppError('TABLE_NOT_FOUND', '数值表不存在')
      const issues = tableIssues(table, tables)
      if (issues.length > 0) {
        throw new AppError(
          'TABLE_INVALID',
          `数值表还有 ${issues.length} 个问题，先修正再导出`,
          issues.slice(0, 5).map((issue) => issue.message).join('\n'),
        )
      }
      return {
        dir: `${record.session.path}\\exports\\tables\\${table.key}`,
        files: [`${table.key}.json`, `${table.key}.csv`],
      }
    },
  }
}
