# 插件类型
每个 `Interface/<名称>.json` 定义一份契约。插件在 `manifest.json` 的 `types` 中声明实现的契约。`routes` 按 HTTP 方法和 Gin 路径匹配，`functions` 按函数名匹配。所有插件实现内置的基础契约 `plugin`，由 SDK 提供 `GET /info` 和 `info`。

在控制器的「契约管理」创建或编辑自定义契约，修改会写入运行目录的 `Interface/` 并立即生效。有插件声明的契约可修改为现有实现均符合的定义。也可以编辑 JSON 文件，由内核在下次启动时加载。

自定义契约用 `unique` 配置实现模式，也可以在控制器里切换。`true` 表示同一时间只启用一个实现，内核在启动插件及其依赖之前检查冲突。`false` 允许多个实现同时运行，各自使用插件路径。旧文件省略 `unique` 时沿用独占。若多个实现已启用，先停用多余实现，再切换为独占。基础契约 `plugin` 由各插件共享。

独占契约的 `prefix` 默认是 `/c/<名称>`，可在契约中设为另一个 `/c/<标识>`。例如 `vm_manager.json` 将列出的 `GET /vms` 和 `POST /vms/:id/power` 发布到 `/c/vm_manager/vms` 和 `/c/vm_manager/vms/:id/power`。契约转发沿用统一 API 鉴权及路由开关。切换为多实现会撤下契约转发。插件地址为 `/p/<包名>/…`。

`vm_lookup` 的 `lookup_vm`、`POST /vms/lookup` 和 `GET /vms/lookup` 演示可选的 Protobuf 签名。`.proto` 定义请求、响应和 unary RPC；`proto_descriptor` 指向同目录下由 `protoc` 生成的描述符。JSON 路由项的 `proto` 和 `proto_functions` 中的函数项引用方法全名及描述符指纹。用 `sdk.Signature(method)` 获取这两个字段，插件清单填写同样的签名。

实现者通过 `sdk.RegisterProtoFunc` 和 `sdk.HandleProto` 绑定生成的 Go 消息类型。调用插件函数可用 `app.CallProto`，HTTP JSON 正文按 Protobuf 的 JSON 映射传输。需要从 URL query 接收结构化参数时，使用 `sdk.HandleProtoQuery`，并在路由契约与插件清单同时填写 `"input_location": "query"`。

`required_fields` 是契约路由项中的 `.proto` 字段名列表；列出的字段必须由客户端提供，其余字段可以省略。插件清单只声明 `proto` 签名和 `input_location`，字段必填策略集中保存在 `Interface/<名称>.json`，由契约管理页编辑。输入只包含已传字段，省略的普通 proto3 标量在 Go 消息里呈现类型默认值（例如数字为 `0`、字符串为空）。如果处理逻辑还要区分“未传”和“显式传入默认值”，请在 `.proto` 中使用 `optional` 字段。重复 query 参数映射为 repeated 字段；未知字段、类型错误、单值字段重复出现和缺少必填字段都会在转发前被拒绝。

内核在转发前检查输入，在发送成功响应前检查输出。省略 Protobuf 签名的入口沿用普通 SDK。修改接口签名时，同步发布契约和插件清单；字段必填规则保存在契约中，保存后立即生效，无需重新打包插件。

重建示例描述符和 Go 消息（需要 `protoc` 与 `protoc-gen-go`）：

```sh
protoc --proto_path=Interface --go_out=. --go_opt=module=openice --descriptor_set_out=Interface/vm_lookup.pb --include_imports vm_lookup.proto
```

启用 Echo 工作台后，可请求 `POST /c/vm_lookup/vms/lookup`，正文为 `{"vmId":"backup-node","requestId":"18446744073709551615"}`。这个例子会在响应中原样返回完整的 `uint64` 请求编号。
