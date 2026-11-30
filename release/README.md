# 发布与更新

更新清单固定托管在 GitHub 公开仓库：

- https://github.com/Tangerine-Living/indie-studio
- 稳定频道 `stable`：`main` 分支根目录的 `latest.json` + `latest.json.sig`
- 开发频道 `dev`：`dev` 分支根目录的 `latest.json` + `latest.json.sig`

源码仓库只保留 `main` / `dev` 两个分支。已发布且固定请求旧 `stable` 分支的客户端需要升级，删除分支不会自动修改旧客户端的更新地址。

应用内不提供清单地址设置，更新源由产品固定。`release/public.b64` 是随源码提交的
Ed25519 公钥，构建时通过 `//go:embed` 嵌入应用；私钥不在这里，也不应进入任何仓库。

## 发布一次更新

1. 构建安装包：`wails build -nsis`
2. 设置 `GH_TOKEN`（有该仓库写权限的 GitHub token，只在当前终端使用）
3. 运行发布脚本：

```powershell
$env:GH_TOKEN = "<token>"
.\scripts\publish-update.ps1 -Version 1.0.0 -Channel stable `
  -Installer build\bin\indie-studio-amd64-installer.exe -Notes "首个稳定版"
```

开发版用 `-Channel dev`。脚本会创建 Release、上传安装包、用私钥生成签名清单，
再把 `latest.json` 与 `.sig` 提交到对应分支根目录，同时在 `main` 的同名通道目录保留兼容镜像。创建 Release 时显式使用对应分支；签名清单的频道名保持 `stable` / `dev`。

私钥默认在 `..\pixelbench-release-keys\private.b64`（与项目目录同级），也可以用
`-KeyFile` 指定。请离线备份，丢失后旧版本将无法验证新清单。