# 十二盐器团队协作指南

这是盐城工学院视觉小说同好会的独立提名站源码包。服务端使用 Go 和 SQLite，页面模板、CSS、JavaScript 与运行所需的图片通过 Go 嵌入。Go 1.23 或更新版本即可构建，无需单独构建前端。

## 先看页面

在解压后的 `twelve-yanqi` 目录用 PowerShell 运行：

```powershell
$env:YANQI_ADDR = '127.0.0.1:8107'
$env:YANQI_PUBLIC_ORIGIN = 'http://127.0.0.1:8107'
$env:YANQI_VNF_ISSUER = 'http://127.0.0.1:8108'
$env:YANQI_CLIENT_ID = 'twelve-yanqi'
$previewBytes = New-Object byte[] 32
$previewRng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
$previewRng.GetBytes($previewBytes)
$previewRng.Dispose()
$env:YANQI_CLIENT_SECRET = [Convert]::ToBase64String($previewBytes)
go run .
```

打开 <http://127.0.0.1:8107/>。以上命令可以独立预览访客首页。登录后的页面需要已配置的 VNF 联调环境；仅生成的本地密钥不能用于授权。若端口被占用，换一个空闲端口，并同步更改 `YANQI_PUBLIC_ORIGIN`。

## 联调登录

- 由 VNF 维护者为团队的联调环境配置 OAuth 客户端。两边使用同一个客户端 ID 和密钥，回调地址必须是 `YANQI_PUBLIC_ORIGIN` 加上 `/auth/vnf/callback`。
- 变量说明见 `.env.example` 和 `README.md`。Go 程序读取进程环境变量，示例文件不会自动载入。请用各自的测试账号和 SQLite 数据库联调。
- VNF 登录使用站内弹窗，前提是授权端允许对应的十二盐器域名嵌入；满足该条件后启用 `YANQI_EMBEDDED_LOGIN=true`。QQ 使用官方授权页，桌面端授权后返回原活动页，手机端在当前标签页返回活动中控。
- 管理后台权限由 VNF 授权返回的社团角色决定。需要联调后台时，请准备具备对应角色的测试账号。

## 代码入口

| 模块 | 入口 |
| --- | --- |
| 站点路由、登录与会话 | `app.go`、`config.go`、`store.go` |
| Bangumi 与 VNDB 搜索、导入和详情 | `catalog.go`、`catalog_handlers.go`、`work_details.go` |
| 提名草稿、实时提名池、后台 | `nomination.go`、`pool.go`、`admin.go` |
| 页面、样式、作品详情弹窗 | `web/index.tmpl`、`web/styles.css`、`web/work-details.js` |
| 提名海报渲染 | `web/nomination-export.js` |

当前提名名单以草稿方式自动保存，支持预览及导出 PNG；海选和投票暂未开放。后台可查看提名统计和导出 CSV。公网项目地址为 <https://yanqi.vnfest.top/>。

## 团队 Git 仓库

团队可在解压目录初始化私有 Git 仓库，把源码、素材和文档提交为初始版本，通过分支协作。归档已提供 `.gitignore`，运行时数据库、密钥和构建产物请继续留在各自的开发环境。提交前可运行 `go test ./...`。
