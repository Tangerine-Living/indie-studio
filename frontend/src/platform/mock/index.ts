/**
 * 浏览器/Playwright 适配器。平台是一个共享上下文加四个
 * 方法组（项目、地图、AI、素材），在此组合，使各领域
 * 各自独立，而桥接表面保持为单一对象。
 */
import type { Platform } from '../types'
import type { MockOptions } from './model'
import { createMockContext } from './context'
import { projectMethods } from './projectMethods'
import { mapMethods } from './mapMethods'
import { aiMethods } from './aiMethods'
import { assetMethods } from './assetMethods'
import { stitchMethods } from './stitchMethods'

export function createMockPlatform(options: MockOptions = {}): Platform {
  const ctx = createMockContext(options)
  return Object.assign(
    { kind: 'mock' },
    projectMethods(ctx),
    mapMethods(ctx),
    stitchMethods(ctx),
    aiMethods(ctx),
    assetMethods(ctx),
  ) as Platform
}

export { resetMockStorage } from './model'
