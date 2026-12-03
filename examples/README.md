# Go 插件开发

本目录的两个程序展示一条完整的调用链：`consumer` 收到 `POST /echo`，调用 `provider` 的 `echo` 函数，把返回的文本写入自己的 SQLite 数据库，再将 JSON 响应送回调用方。两个插件各自通过 `//go:embed manifest.json` 携带清单，打包时使用同一文件。

## 从示例创建插件

复制一个示例目录，修改清单中的反向域名包名、作者、说明和语义版本。每个插件在 `types` 中声明 `plugin`，在 `routes` 中写入 `GET /info`，在 `functions` 中写入 `info`。SDK 自动注册这两个入口并返回当前插件的完整清单。其他接口类型由运行目录里的 `Interface/<类型名>.json` 定义，声明类型意味着同时实现该类型要求的路由和函数。

在 `main` 中调用 `sdk.Serve(manifest, setup)`。宿主启动新插件进程并分配私有数据目录后，SDK 打开 SQLite 并执行 `setup`。在这里注册处理器、迁移数据库，并将初始化错误返回给宿主。实际注册的路由和函数要与清单逐项对应；不一致时，控制器会显示启动错误和具体缺项。

| SDK 方法 | 用法 |
| --- | --- |
| `app.Handle(method, path, gin.HandlerFunc)` | 注册插件相对路径，例如 `POST /echo`。宿主通过 `/p/<包名>/echo` 转发。 |
| `app.RegisterFunc(name, handler)` | 注册可供依赖方调用的函数。处理器接收 `context.Context`、`json.RawMessage`，返回可编码为 JSON 的值和错误。 |
| `app.DB()` | 获取插件私有的 `*gorm.DB`。用 `WithContext(ctx)` 执行查询、写入和迁移。 |
| `app.Catalog(ctx)` | 获取宿主当前的插件清单列表，检查依赖插件公开的函数。 |
| `app.Config(ctx, &config)` | 将控制器中保存的本插件配置解码到结构体或 map。 |
| `app.SetLogo(ctx, binary)` | 提交插件 Logo；在清单声明 `"logo":"runtime"`，并在 `setup` 中调用。 |
| `app.Logger().Info(ctx, message)` | 写入带插件身份的宿主日志；另有 `Debug`、`Warn`、`Error`。 |
| `app.Call(ctx, pkg, function, input, &output)` | 让宿主调用目标插件的公开函数，输入和输出经 JSON 编码。 |

跨插件调用时，请在清单 `dependencies` 中声明目标包及版本约束。函数和初始化逻辑使用 SDK 传入的 `ctx`，Gin 处理器使用 `c.Request.Context()`。这些上下文关联当前调用的身份、取消信号和回调通道。数据库迁移示例位于 `consumer/main.go`；函数的输入验证示例位于 `provider/main.go`。函数清单中的 `input`、`output` 字符串描述 JSON 格式，具体字段校验在处理器中完成。

`presentation` 和 `provider-ui` 是 Echo 工作台示例：以 Module Federation 提供模拟 Hyper-V 的主机概览和虚拟机管理，并演示 Logo、Markdown 和配置表单。见 [插件页面与配置](../docs/plugin-presentation.md)。

每次宿主请求拥有独立的回调流；处理器返回时该流结束。请在返回之前完成依赖调用、配置读取及宿主日志写入。SDK 为每次调用设置 30 秒上限，宿主可指定更短的截止时间。每次请求最多发起 128 次宿主回调；HTTP 请求体上限为 2 MiB，响应体上限为 8 MiB，请求和响应头各为 64 KiB。所有处理器应在 `setup` 返回前完成注册。

## 构建和打包

在仓库根目录运行下面的 PowerShell 示例。插件使用纯 Go SQLite 驱动，交叉构建可设置 `CGO_ENABLED=0`。分别给 Windows、Linux 生成目标二进制后，将包放入运行目录的 `plugin/`。

```powershell
New-Item -ItemType Directory -Force build, plugin | Out-Null
$env:CGO_ENABLED = '0'
$env:GOARCH = 'amd64'
foreach ($name in 'provider', 'consumer') {
  $env:GOOS = 'windows'
  go build -trimpath -ldflags '-s -w' -o "build/$name.exe" "./examples/$name"
  $env:GOOS = 'linux'
  go build -trimpath -ldflags '-s -w' -o "build/$name-linux" "./examples/$name"
  Remove-Item Env:GOOS
  go run ./cmd/icepack -manifest "examples/$name/manifest.json" -out "plugin/$name.zip" -bin "windows_amd64=build/$name.exe" -bin "linux_amd64=build/$name-linux"
}
```

`icepack` 校验清单，使用 ZIP Store 存放 `manifest.json`、`bin/windows_amd64/plugin.exe` 和 `bin/linux_amd64/plugin`。每个目标用一个 `-bin`；其他接口定义目录可通过 `-interfaces` 传入。发布目录 `release/plugin/` 提供两个示例的预构建包。

## 验证两个示例

打开控制器，重新扫描插件，启用 `com.example.provider` 和 `com.example.consumer`。在已认证的 API 会话中请求：

```http
POST /p/com.example.consumer/echo
Content-Type: application/json

{"text":"hello OPENICE"}
```

预期状态码为 `200`，响应为 `{"text":"hello OPENICE"}`。成功响应表示 provider 已处理请求，consumer 已向自己的 `echo_records` 表写入一条记录。还可访问 `GET /p/com.example.provider/info` 核对版本和函数。SDK 运输层和打包逻辑可在仓库根目录用 `go test ./sdk ./cmd/icepack` 验证。
