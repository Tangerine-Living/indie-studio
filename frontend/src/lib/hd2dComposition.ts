import type { AssetType, StyleGuide } from '../domain/types'
import { styleIdForGuide } from './assetStyles'

/** 仅这个完整预设可可靠撤回正面站姿；任何手写改动均保留。 */
export const DEFAULT_CHARACTER_PROMPT = '像素风游戏角色单帧立绘，全身，正面站姿，主体居中、脚底对齐，统一光源方向，纯色背景，轮廓清晰'

const FRAMING: Partial<Record<AssetType, string>> = {
  sprite: 'full body with both feet fully visible',
  prop: 'single prop, entire object visible',
  building: 'entire building with complete roof and foundation visible',
}
const MARGIN = 'isolated asset, centered with clear empty margins on all sides, no cropping'
// 生成台尚无图集请求字段：除入口标记外，也保守识别用户明确写出的图集/多帧请求。
const MULTI_ASSET = /sprite[\s-]*sheet|tile[\s-]*set|\b(?:atlas|sheet|frames|multi[ -]?view|(?:prop|asset)\s+(?:set|collection))\b|图集|精灵表|多帧|序列|[多四八4-9]\s*[向帧]|\d+\s*(?:列|行)|道具(?:组合|套装)|成组排列/i

/** 构造有效草稿；不修改用户输入，也不在 prepare/submit 层再次追加。 */
export function composeHD2DDraft(input: {
  prompt: string
  assetType: AssetType
  guide?: StyleGuide | null
  mapIntent?: boolean
  atlas?: boolean
  inpaint?: boolean
}): string {
  const { prompt, guide } = input
  const framing = FRAMING[input.assetType]
  if (!prompt.trim() || styleIdForGuide(guide) !== 'hd2d' || !framing || input.mapIntent || input.atlas || input.inpaint || MULTI_ASSET.test(prompt)) return prompt
  let draft = prompt
  const conflictingView = ['3/4-topdown-orthographic', 'top-down', 'side', 'side-view'].includes(guide!.perspective)
  if (input.assetType === 'sprite' && draft === DEFAULT_CHARACTER_PROMPT && conflictingView) draft = draft.replace('正面站姿', '站姿')
  for (const fragment of [framing, MARGIN]) {
    if (!draft.toLowerCase().includes(fragment.toLowerCase())) draft = `${draft}, ${fragment}`
  }
  return draft
}
