import type { Platform } from './types'
import { createMockPlatform } from './mock/index'
import { createWailsPlatform } from './wails'

/**
 * 桌面构建会编译进 __DESKTOP__，因此浏览器 mock 被剔除
 * 在打包产物之外；`vite dev` 与测试运行仍保留它。桥接
 * 无论如何都只能通过运行时对象访问。
 */
const desktop = typeof __DESKTOP__ !== 'undefined' && __DESKTOP__

export const platform: Platform = desktop ? createWailsPlatform() : createMockPlatform()

export type { Platform } from './types'
