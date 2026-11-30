/**
 * 切换页面会卸载编辑屏幕。缩放、网格、工具这些“我上次看到的位置”必须
 * 比组件活得更久，否则每次回来都会被重置成默认值。
 *
 * 状态只保存在内存里：关闭应用即丢弃。它是临时的视图位置，
 * 而不是要写进项目文件、跟着项目走的偏好。
 */
const views = new Map<string, unknown>()

/** 读取某个视图键的存档；从未保存过时返回 null。 */
export function readView<T>(key: string): T | null {
  const value = views.get(key)
  return value === undefined ? null : (value as T)
}

/** 覆盖写入某个视图键的存档。 */
export function writeView<T>(key: string, value: T): void {
  views.set(key, value)
}

/** 清空全部存档；测试每个用例都应从空状态开始。 */
export function clearViewState(): void {
  views.clear()
}