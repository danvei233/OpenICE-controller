# OPENICE
一个 Go 插件内核，两种本地控制器入口。运行程序打开桌面窗口，`openice web` 打开系统浏览器，`openice serve` 单独运行内核。桌面壳与浏览器使用同一个 React + TypeScript + Vite 控制台，使用 shadcn/ui 侧栏和控件，关闭窗口后插件继续运行。

## 运行发布包
解压对应平台的完整发布包到当前用户可写的目录。Windows 双击 openice.exe（需 WebView2）；Linux 运行 ./openice（需 GTK3、WebKitGTK 4.1、bubblewrap，沙箱需要可用的非特权用户命名空间）。Linux 请放在原生文件系统，以确保权限和 SQLite 文件锁正确工作。
主程序默认用自身所在目录作为运行目录；`--home DIR` 或环境变量 `OPENICE_HOME` 可指定绝对路径。每个运行目录只允许一个内核。公开 API 默认监听 127.0.0.1:18820，本地控制器使用单独的随机回环端口。浏览器入口请通过 `openice web` 打开，以交换本地会话票据。

桌面默认显示插件管理页。使用列表开关启用或停用插件；在插件设置的「路由」中可单独关闭 handler。配置表单由插件清单生成，早期插件仍可用 JSON 编辑。插件注册的页面独占工作区，清单声明的侧栏入口会自动显示，最多 5 个，所有页面均可从「插件设置 → 页面」打开。侧栏还有运行日志、HTTP 路由和函数目录。左下角支持暗色、浅色和跟随系统，配色使用 shadcn/ui 的 Neutral。
启用消费方会自动启动提供方。要查看两者的调用结果，先启用消费方，再通过外部 API 请求 `POST /p/com.example.consumer/echo`，正文为 `{"text":"hello"}`。正常响应包含提供方返回的文本；消费方将它记录在自己的 SQLite 表中。

## 外部 API
开发环境可使用 `openice serve --home . --debug`，并用以下命令体验示例。调试开关只适用于回环监听，管理页始终使用本地会话。
```sh
curl -X PUT -H 'Content-Type: application/json' -d '{"enabled":true}' http://127.0.0.1:18820/api/v1/plugins/com.example.consumer/state
curl -H 'Content-Type: application/json' -d '{"text":"hello"}' http://127.0.0.1:18820/p/com.example.consumer/echo
```
正式模式传 `apikey` 请求头。主程序附带签发工具，方便脚本调用：
```sh
KEY=$(./openice token --method GET --target /api/v1/routes)
curl -H "apikey: $KEY" http://127.0.0.1:18820/api/v1/routes
```
带正文的请求使用 `--body FILE`，发送时使用同一文件的原始字节。Go 调用方可直接使用 `clientauth.Token`。首版内置管理员身份 local-admin；密钥位于受限目录 data/private/admin.key。凭证有效期 30 秒，每次请求单独生成，重放记录保存到内核数据库。远程监听示例：`openice serve --listen 0.0.0.0:8443 --tls-cert cert.pem --tls-key key.pem`。

| 路径（以 /api/v1 为前缀） | 操作 |
| --- | --- |
| GET /status、/plugins、/plugins/:pkg | 内核状态、插件目录、插件详情 |
| GET /routes、/functions | 清单声明、实际可用状态 |
| PUT /plugins/:pkg/state | {"enabled":true}；级联停用加 "cascade":true |
| PUT /plugins/:pkg/route | {"method":"POST","path":"/echo","enabled":false} |
| GET、PUT /plugins/:pkg/config | 获取、保存插件专属 JSON 对象（64 KiB） |
| PUT /plugins/:pkg/logo | 上传 PNG、JPEG 或 GIF 原始二进制，返回内容摘要 |
| GET /plugins/:pkg/logo/:digest | 读取按摘要缓存的 PNG |
| GET /logs、/events | 最近日志、SSE 日志流 |
| POST /command、/rescan、/shutdown | 执行框架命令、重新发现包、停止内核 |

## 插件和存储
```text
plugin/                         # ZIP Store，按清单扫描
Interface/                      # 扩展类型契约
data/db/core/main.sqlite        # 内核状态、插件配置、重放记录
data/db/<包名>/main.sqlite      # 插件自己的 GORM 数据库
data/cache/<摘要>/              # 当前平台的可执行文件
data/cache/logos/<摘要>.png     # 插件 Logo 缓存
data/log/<包名>.jsonl           # 分插件日志
data/private/                   # 启动器票据交换凭证和 API 密钥
```
第三方插件首次发现时停用。沙箱先建立，再执行插件代码。Windows 使用 AppContainer、ACL、Job Object；Linux 使用 bubblewrap 私有命名空间、只读镜像和 seccomp。内核与插件通过继承的标准输入输出管道通信，使用 HashiCorp 的 GRPCPlugin 服务契约；SDK 在每次调用的双向 gRPC 流中回调内核，插件没有管理凭据。首版 HTTP 处理为有界请求/响应模式，面向 JSON 和常规 HTTP 接口；SDK 文档说明具体限制。运行不可信代码时仍应在受维护的操作系统上部署并设置宿主资源配额。
安装或替换插件：将完整 ZIP 放入 plugin/，执行 rescan；升级正在运行的插件时先停用、替换、重新扫描，再启用。数据保留在原包名目录。编写和打包见 [示例开发指南](examples/README.md)、[插件页面与配置](docs/plugin-presentation.md) 和 [类型契约](Interface/README.md)。

控制器侧栏的「契约管理」可以查看和编辑契约，并启停实现插件。独占契约只启用一个实现，清单内的 HTTP 路由通过契约前缀访问，例如 Echo 工作台的 `GET /c/vm_manager/vms`。多实现契约允许各实现按插件路径同时服务。

## 源码构建
依赖 Go 1.25、Node 22 和 npm。前端构建结果嵌入主程序，可离线打开。
```sh
cd web && npm ci && npm run build && cd ..
go test -tags headless ./...
# Windows 原生窗口
go build -tags production -ldflags "-s -w -H windowsgui" -o openice.exe ./cmd/openice
# Linux 原生窗口：需 GTK3 和 WebKitGTK 4.1 的开发包
go build -tags production,webkit2_41 -ldflags "-s -w" -o openice ./cmd/openice
# 纯后端/系统浏览器版本
go build -tags headless -o openice ./cmd/openice
```
Air 读取根目录 .air.toml；开发时可运行 `air`，再运行 `npm --prefix web run dev` 并打开 `http://127.0.0.1:5173`。Vite 负责前端热更新，Go 文件改动由 Air 自动重建内核；开发界面经 Vite 代理到 Air 的 `127.0.0.1:18820` debug API。端口变更时可通过 `OPENICE_DEV_API` 指定代理目标。独立构建前端可运行 `npm --prefix web run build`，构建完成后通知 Air 重建开发内核。内核就绪后，在项目根目录运行 `.\release\windows_amd64\openice.exe desktop --home .` 打开桌面；热重启会更换管理端口，重新打开桌面即可建立新会话。使用 PowerShell 7 执行 `./scripts/release.ps1`，可在当前平台重建完整发布包。运行真实集成测试时设置 `OPENICE_TEST_BUNDLES` 指向同时包含两个示例 ZIP 的绝对路径，再执行 `go test -count=1 -run TestRealPlugins ./internal/runtime`。沙箱测试使用两个真实子进程检查文件和网络权限。独立验收发布包使用 `python scripts/smoke_release.py 主程序路径 示例ZIP目录`。

浏览器管理会话同时校验 HttpOnly Cookie 和当前源的会话证明。运行时记住已启用插件包的 SHA-256；重启发现摘要变化时，保留数据和清单，等待明确启用新版本。
