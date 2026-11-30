# Indie Studio · 像素工坊

面向 2D / 2.5D 游戏制作的本地桌面工作台，集成项目管理、AI 素材生成、像素编辑和地图制作，最终导出到 Godot、Tiled 或通用格式。它不是游戏引擎。

## 功能

- **项目与制作管理**：文件夹式项目、任务看板、素材评审、设定资料、数值表和里程碑，支持任务与素材关联。
- **AI 素材生成**：对接本地 ComfyUI 和 OpenAI 兼容接口，支持参考图、提示词准备、任务队列、取消与结果采用；局部重绘和地图扩图复用已有素材。
- **HD-2D 工作流**：风格指南约束构图、视角、光照和色数；保留生成原图，可从当前版本或原图重新像素化。推荐参数不会覆盖已有手调。
- **素材与后处理**：图片导入、内容去重、标签、版本对比；网格重建、缩放、OKLab 限色、抖动、描边、透明边与接缝检查，预览确认后保存新版本。
- **像素编辑**：画笔、选区、填充、图层、撤销重做，以及帧时间轴、洋葱皮、精灵表切片与导出。
- **地图制作**：正交与等距视图、瓦片图层、自动拼接、对象、碰撞、Y 排序、地图扩展与拼接工作区。
- **导出**：PNG 与素材元数据、精灵表 JSON、Tiled TMX/TSX、通用地图 JSON，以及 Godot 4 工程。

AI 生成需要自行配置服务或 API Key，模型效果不等同于最终游戏素材。浏览器模式使用 mock 数据，不能代替桌面端的真实生成、图片处理或文件导出。

## 架构

```text
Vue 界面 / Pinia 状态
        │
        ▼
frontend/src/platform       统一平台接口与 Zod 数据校验
        ├── mock/           浏览器开发：localStorage 与模拟服务
        └── wails.ts        桌面：调用 Go App 绑定
                │
                ▼
Go 业务模块                 项目存储、图像处理、生成队列、导出
        ├── 文件系统        JSON / PNG / 不可变素材版本
        └── AssetServer     图片与大文件传输
```

交互和 Canvas 编辑在前端；持久化、像素处理、生成服务调用与导出在 Go。项目数据使用普通文件，不依赖数据库；API Key 存在应用配置目录，不写入项目，Windows 使用 DPAPI 保护。

### 代码目录

| 目录 | 职责 |
|---|---|
| `app.go`、`app_native.go`、`main.go` | Wails 入口、绑定和应用服务 |
| `internal/project/` | 项目模型、文件存储、锁与数据迁移 |
| `internal/assets/`、`internal/imageproc/` | 素材、版本、原图归档与像素处理 |
| `internal/generate/` | AI 适配器、SDXL 工作流、提示词准备与队列 |
| `internal/export/`、`internal/update/` | 引擎导出、签名更新校验 |
| `frontend/src/screens/`、`components/` | 页面和共享组件 |
| `frontend/src/domain/`、`platform/`、`stores/` | 类型校验、平台适配与状态 |
| `frontend/src/editor/`、`maps/` | 像素编辑与地图模型、工具和渲染 |
| `scripts/`、`.github/workflows/` | 构建、发布脚本和 CI |

项目文件主要是 `project.json`、`assets/`、`maps/`、`quests/`、`palettes/` 等；生成任务和缓存位于项目的 `.workbench/`，导出结果位于 `exports/`。源码中的 `pixelbench` 模块名和部分配置目录名为兼容历史数据保留。

## 技术栈

| 部分 | 技术 |
|---|---|
| 桌面与后端 | Go 1.25、Wails 2.17、Windows WebView2 |
| 界面 | Vue 3、TypeScript、Pinia、vue-i18n |
| 样式与构建 | Tailwind CSS 4、Lucide、Vite 7 |
| 数据与图像 | JSON、Zod、Go 图像库、Canvas 2D |
| 测试 | Go testing、Vitest、Vue Test Utils、vue-tsc |

## 开发

以下命令在仓库根目录执行。桌面端主要在 Windows 开发和验证，需要 Go 1.25、Node.js 22、npm 和 WebView2 Runtime；只开发浏览器界面不需要 WebView2 或 ComfyUI。

安装 Wails CLI：

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0
```

安装项目依赖：

```powershell
go mod download
```

```powershell
npm --prefix frontend ci
```

启动桌面开发环境：

```powershell
wails dev
```

仅启动浏览器 mock 界面：

```powershell
npm --prefix frontend run dev
```

### 检查与构建

先构建前端，生成 Go 嵌入所需的 `frontend/dist`：

```powershell
npm --prefix frontend run build:desktop
```

```powershell
go test ./...
```

```powershell
go vet ./...
```

```powershell
npm --prefix frontend test
```

```powershell
npm --prefix frontend run typecheck
```

构建桌面程序，产物位于 `build/bin/`：

```powershell
wails build
```

便携包与 NSIS 安装包使用 [scripts/package.ps1](scripts/package.ps1)；签名清单与发布流程见 [release/README.md](release/README.md)。不要提交 API Key、签名私钥、模型、个人项目或本地验收产物。

## 分支与版本

- **`main`**：稳定分支，接收经过验证的发布代码。
- **`dev`**：开发分支，日常功能和修复在这里集成。

两分支均运行 CI。安装包以 [GitHub Releases](https://github.com/Tangerine-Living/indie-studio/releases) 为准；源码分支更新不会自动生成或发布安装包。更新频道仍称 `stable` / `dev`，分别从 `main` / `dev` 读取签名清单。

## 许可

目前尚未指定开源许可证。
