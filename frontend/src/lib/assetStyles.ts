import { DEFAULT_NEGATIVE_PROMPT, type StyleGuide } from '../domain/types'

/**
 * 素材风格模板。
 *
 * 这些不是从某张风格卡上抄下来的文案，而是把公开资料里反复出现的
 * 硬约束（硬件色板容量、像素密度、描边与明暗的组织方式）折成我们
 * 自己的风格指南字段：视角、描边、受光、色数、风格锚点与负面词。
 * 套用时只覆盖模板声明过的字段，其余保持项目原有设定。
 *
 * 参考依据：硬件色板数值（NES 54 色、SNES 15 位色、Game Boy 4 阶、
 * PICO-8 16 色）来自公开的硬件与标准资料；像素画的工艺约束
 * （硬边、限色、剪影优先、可平铺）来自通行的像素画教程与制作规范。
 */
export interface AssetStyleTemplate {
  id: string
  /** 中文名，卡片主标题。 */
  name: string
  /** 英文副标题，仅作快速辨识。 */
  en: string
  /** 一句话定位，卡片上直接显示。 */
  summary: string
  /** 这条风格真正要守住的要点。 */
  traits: string[]
  /** 代表作，只用于对照风格，不参与生成。 */
  references: string[]
  /**
   * 套用时写进项目风格指南的字段。视角只在风格本身决定了视角时
   * 才给出（例如俯视 RPG），否则沿用项目当前设定。
   */
  guide: Partial<StyleGuide> & Pick<StyleGuide, 'outline' | 'light' | 'maxColors' | 'stylePrompt' | 'negativePrompt'>
  /** AI 落地建议：生成之后还要做什么。 */
  tips: string
}

/** 像素类风格共用的负面词：这些会直接毁掉硬边与限色。 */
const PIXEL_NEGATIVE = 'blurry, anti-aliasing, smooth gradients, photorealistic, text, watermark, extra limbs'

/**
 * 取消风格时回到的默认值。视角属于生成台的构图设定，
 * 不随“取消风格”一起重置。
 */
export const STYLE_DEFAULTS = {
  outline: '1px-dark',
  light: 'top-left',
  maxColors: 16,
  stylePrompt: '',
  negativePrompt: DEFAULT_NEGATIVE_PROMPT,
}

/** 无身份的旧 HD-2D 项目只能通过完整旧指纹识别，不能凭一句相似描述启用。 */
const LEGACY_HD2D: StyleGuide = {
  perspective: '3/4-topdown-orthographic', outline: 'none', light: 'top-left', maxColors: 40,
  stylePrompt: 'high-resolution pixel art: denser pixel grid, fine value layering, clean subject edges, ready for 3d scene lighting',
  negativePrompt: `${PIXEL_NEGATIVE}, over-sharpened, noisy`,
}

/** 明确身份优先；空锚点和未知身份不会回退成 HD-2D。 */
export function styleIdForGuide(guide: StyleGuide | null | undefined): string | null {
  const prompt = guide?.stylePrompt?.trim()
  if (!guide || !prompt) return null
  if (guide.styleId !== undefined) return ASSET_STYLES.some((style) => style.id === guide.styleId) ? guide.styleId : null
  if ((Object.keys(LEGACY_HD2D) as (keyof StyleGuide)[]).every((key) => guide[key] === LEGACY_HD2D[key])) return 'hd2d'
  // 其他旧模板继续按原有锚点识别；新版 HD-2D 必须由入口写入身份。
  return ASSET_STYLES.find((style) => style.id !== 'hd2d' && style.guide.stylePrompt.trim() === prompt)?.id ?? null
}

export function applyAssetStyle(guide: StyleGuide, template: AssetStyleTemplate): StyleGuide {
  return { ...guide, ...template.guide, styleId: template.id }
}

export function clearAssetStyle(guide: StyleGuide): StyleGuide {
  const { styleId: _identity, ...metadata } = guide
  return { ...metadata, stylePrompt: '', negativePrompt: '' }
}

export const ASSET_STYLES: AssetStyleTemplate[] = [
  {
    id: 'nes-8bit',
    name: '8 位复古',
    en: '8-BIT',
    summary: '粗颗粒、纯色块、高对比剪影，像 NES 时代的精灵。',
    traits: ['单个精灵 3–4 色（含描边）', '硬边像素，没有抗锯齿', '靠剪影和明暗对比读形'],
    references: ['铲子骑士 Shovel Knight', '蔚蓝 Celeste'],
    guide: {
      outline: '1px-dark',
      light: 'top-left',
      maxColors: 8,
      stylePrompt: '8-bit pixel art: chunky pixels, flat color blocks, high-contrast shading within 3 colors, hard edges, no anti-aliasing, flat background',
      negativePrompt: `${PIXEL_NEGATIVE}, soft shadows, excessive detail`,
    },
    tips: 'NES 色板共 54 色，一个精灵通常只占 3 色加透明；导出后按整数倍放大，别让小尺寸图被引擎平滑。',
  },
  {
    id: 'snes-16bit',
    name: '16 位 RPG',
    en: '16-BIT',
    summary: '俯视 3/4 视角，配色丰富但克制，抖动代替渐变。',
    traits: ['16 色一组的分层调色板', '有序抖动做明暗过渡', '地形要能四向无缝拼接'],
    references: ['星露谷物语 Stardew Valley', '歧路旅人 II'],
    guide: {
      perspective: '3/4-topdown-orthographic',
      outline: '1px-dark',
      light: 'top-left',
      maxColors: 24,
      stylePrompt: '16-bit RPG pixel art: three-quarter top-down view, rich but restrained palette, 1px dark outline, light ordered dithering for shading',
      negativePrompt: `${PIXEL_NEGATIVE}, realistic lighting`,
    },
    tips: '照 SNES 的思路按 16 色一组组织调色板；地形瓦片先验证四向可拼接，再打磨细节。',
  },
  {
    id: 'hd2d',
    name: '高清像素',
    en: 'HD-2D',
    summary: '更高像素密度与细腻明暗，精灵叠进 3D 场景也不违和。',
    traits: ['同一场景像素密度必须一致', '本体仍是硬边像素', '立体感交给场景光影'],
    references: ['歧路旅人 Octopath Traveler'],
    guide: {
      perspective: '3/4-topdown-orthographic',
      outline: 'none',
      light: 'top-left',
      maxColors: 40,
      stylePrompt: 'HD-2D pixel art: crisp pixel clusters, limited stepped shading, distinct material regions, clean readable silhouette',
      negativePrompt: `${PIXEL_NEGATIVE}, over-sharpened, noisy`,
    },
    tips: 'HD-2D 的立体感来自场景的景深与泛光，不是把精灵画得更写实；同一画面别混用不同像素密度。',
  },
  {
    id: 'ink-2d',
    name: '手绘墨线',
    en: 'INK & 2D',
    summary: '墨线勾边、低饱和冷色，靠前中后景拉开纵深。',
    traits: ['线宽统一后再上色', '背景低饱和、前景高对比', '剪影要能一眼认出来'],
    references: ['空洞骑士 Hollow Knight', '茶杯头 Cuphead'],
    guide: {
      outline: '1px-dark',
      light: 'top-left',
      maxColors: 32,
      stylePrompt: 'hand-drawn 2d: ink outlines, muted cool palette, soft light bloom, clear foreground, midground and background layers',
      negativePrompt: `${PIXEL_NEGATIVE}, photo, painterly strokes`,
    },
    tips: '先定线宽再谈配色；角色与背景用明度差分层，不要靠颜色数量堆细节。',
  },
  {
    id: 'painterly',
    name: '厚涂插画',
    en: 'PAINTERLY',
    summary: '粗黑描边配戏剧光影，笔触可见、对比强烈。',
    traits: ['先定 3–5 个主色', '漫画分镜式的光影', '角色立绘辨识度优先'],
    references: ['哈迪斯 Hades'],
    guide: {
      outline: 'none',
      light: 'top-left',
      maxColors: 48,
      stylePrompt: 'painterly illustration: thick dark outlines, strong value contrast, visible brushwork, dramatic comic lighting',
      negativePrompt: 'flat color blocks, vector look, low contrast, blurry, text, watermark, extra limbs',
    },
    tips: '先用风格参考图固定角色的脸型和配色，再批量生成动作帧，否则跨图一致性会崩。',
  },
  {
    id: 'cel-shaded',
    name: '卡通渲染',
    en: 'CEL-SHADING',
    summary: '阶式光照 + 粗描边，像动画片一样的平涂体积。',
    traits: ['明暗分成 2–3 阶', '描边由后处理统一加', '模型保持中低面数'],
    references: ['完美音浪 Hi-Fi Rush', '原神'],
    guide: {
      outline: '1px-dark',
      light: 'top-left',
      maxColors: 32,
      stylePrompt: 'cel shading: stepped lighting, flat color blocks, thick outlines, anime style',
      negativePrompt: 'realistic materials, soft gradients, low contrast, photo, text, watermark, extra limbs',
    },
    tips: '引擎内用 Toon Shader 加后处理描边；纹理只保留色块，别贴写实材质。',
  },
  {
    id: 'watercolor',
    name: '水彩绘本',
    en: 'WATERCOLOR',
    summary: '柔和渐变、纸张纹理、发光粒子，适合叙事场景。',
    traits: ['背景可以交给 AI 单独生成', '角色用清晰剪影与背景分开', '色彩跟随剧情段落变化'],
    references: ['GRIS', '奥日与萤火意志'],
    guide: {
      outline: 'none',
      light: 'top-left',
      maxColors: 48,
      stylePrompt: 'watercolor storybook: soft gradients, paper texture, glowing particles, fairy-tale mood',
      negativePrompt: 'hard-edged color blocks, vector look, photorealistic, text, watermark, extra limbs',
    },
    tips: '可交互物一定要和背景拉开形状与明度差，否则玩家在花花绿绿的背景里找不到落脚点。',
  },
  {
    id: 'lowpoly',
    name: '低多边形',
    en: 'LOW POLY',
    summary: '极简面数与平坦块面，风格化而不是模仿现实。',
    traits: ['纯色或顶点着色', '块面边界清晰', '对独立开发者最省成本'],
    references: ['短途远足 A Short Hike', 'SUPERHOT'],
    guide: {
      outline: 'none',
      light: 'top-left',
      maxColors: 24,
      stylePrompt: 'low poly 3d: minimal polygons, flat faceted shading, vertex colors, stylized not realistic',
      negativePrompt: 'high polygon count, realistic textures, soft gradients, blurry, text, watermark, extra limbs',
    },
    tips: '先低分辨率渲染再像素化，能顺带拿到复古 3D 的味道；同一场景的体块尺寸要统一。',
  },
  {
    id: 'voxel',
    name: '体素',
    en: 'VOXEL',
    summary: '立方体拼出的世界，等距视角，天然支持破坏与建造。',
    traits: ['统一的体素尺寸', '等距视角读形', '颜色即材质'],
    references: ['拆迁 Teardown', '我的世界 Minecraft'],
    guide: {
      outline: 'none',
      light: 'top-left',
      maxColors: 32,
      stylePrompt: 'voxel art: blocky cubic world, isometric view, crisp faces, destructible and buildable',
      negativePrompt: 'curved surfaces, realistic materials, soft gradients, blurry, text, watermark, extra limbs',
    },
    tips: '用 MagicaVoxel 免费建模并锁定同一套色板；体素尺寸不一致会让整张场景显得脏。',
  },
  {
    id: 'flat-minimal',
    name: '极简扁平',
    en: 'FLAT',
    summary: '几何图形加大面积留白，信息优先、颜色极少。',
    traits: ['整套只用 6–8 色', '圆、直线、45° 折线就能表达', '留白比装饰更重要'],
    references: ['迷你地铁 Mini Metro', '纪念碑谷'],
    guide: {
      perspective: 'top-down',
      outline: 'none',
      light: 'top',
      maxColors: 12,
      stylePrompt: 'minimal flat design: geometric shapes, generous whitespace, strict limited palette, information first',
      negativePrompt: 'gradients, shadows, textures, realistic, cluttered detail, text, watermark, extra limbs',
    },
    tips: '这类图更适合用 SVG 或程序化绘制；如果交给 AI，事后一定要压到统一色板并去掉噪点。',
  },
]
