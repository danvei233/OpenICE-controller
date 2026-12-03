# 插件页面与配置

清单可用 `description` 写 Markdown，用 `project_url` 填 HTTP(S) 项目地址，用 `license` 填许可证名称。路由和函数各自支持 `docs`：`summary` 为常显的 Markdown 功能说明，`input`、`output` 可写 JSON Schema 对象，`examples` 为带 `name`、`input`、`output` 的示例数组。输入、输出和示例默认各自折叠。模型用于展示，处理器负责验证实际调用输入。已有函数的字符串签名继续显示；在 Go 中建议用命名字段初始化 `sdk.Route` 和 `sdk.Function`。

## Logo

静态 Logo 在清单填 `"logo":"logo.png"` 并用 `icepack -logo ./logo.png` 打包。要在插件初始化时提交，用 `"logo":"runtime"` 加 `app.SetLogo(ctx, binary)`。管理员也可以向 `PUT /api/v1/plugins/:pkg/logo` 发送图片原始字节。支持 PNG、JPEG 和 GIF，输入最多 512 KiB，最大 512×512；GIF 采用首帧。内核统一转为 PNG，按内容摘要复用磁盘及浏览器缓存。

## 配置表单

`config_schema` 是按显示顺序排列的数组。`section` 以 `label` 确定小节标题，`divider` 插入分隔线。每个数据项以 `name` 指定保存到 JSON 的键，以 `label` 指定显示名。可填写 Markdown `info`；填写后显示说明按钮，`show_info:false` 可隐藏。

| `type` | 控件与规则 |
| --- | --- |
| `text`、`textarea`、`password` | 单行、多行、密码输入；支持 `min_length`、`max_length` 和 Go 正则 `pattern` |
| `number`、`integer` | 数值或整数；支持 `minimum`、`maximum` |
| `select` | 单选；`options` 项声明 `value` 和 `label` |
| `switch` | 布尔开关 |

字段支持 `required` 与同类型的 `default`。无已保存值时，控制器和插件 SDK 读取相同的默认值。内核校验后保存，有错误返回 HTTP 422 和对应字段；已保存的额外键会随表单一起保留。

## Module Federation 插件页面与侧栏

`web_pages` 声明最多 32 个页面。页面 `id` 在插件内唯一；`entry` 指向 ESM federation 容器，`module` 是导出的模块名，`title` 是顶部导航显示的页面标题。从插件列表点击已启用的插件，优先打开声明了 `default:true` 的页面。旧清单的单页 `web` 仍可从插件设置的「页面」打开；新插件使用以下格式：

```json
{
  "web_pages": [
    {"id":"home","title":"主机概览","entry":"remoteEntry.js","module":"./Panel","default":true,"calls":["list_vms"]},
    {"id":"guide","title":"虚拟机管理","entry":"remoteEntry.js","module":"./Guide","calls":["list_vms","power_vm"]}
  ],
  "sidebar": [{"page":"home"},{"page":"guide"}]
}
```

`sidebar` 单独列出要加入导航的页面 ID，可用 `label` 改写侧栏文字。宿主按插件目录及清单顺序展示前 5 个入口。「插件设置 → 页面」列出所有注册页面，并提供跳转按钮。页面独占工作区，顶部保留「插件设置」入口。插件停用时，可通过页面入口看到启用提示。

每个模块导出 `mount(root, api)`：

```js
export async function mount(root, { ui, call, navigate }) {
  const vms = await call("list_vms");
  root.append(ui.card("虚拟机", ui.show({ 台数: vms.length })));
  root.append(ui.table(["名称", "状态"], vms.map(vm => [vm.name, vm.state])));
  const button = document.createElement("button");
  button.textContent = "管理虚拟机";
  button.onclick = () => navigate("guide");
  root.append(button);
}
```

`card(title, content)`、`show(fields)`、`table(headers, rows)` 返回 DOM 节点。前端自行打包框架依赖和资源，用相对路径加载 chunk。页面在独立 iframe 内运行，从控制器继承明暗主题；`call(name, input)` 调用该页面在 `calls` 中列出的函数，`navigate(pageID)` 打开同一插件注册的页面并更新宿主导航与历史记录。

在仓库根目录打包 Windows 示例：

```powershell
Push-Location examples/provider-ui
npm ci
npm run build
Pop-Location
New-Item -ItemType Directory -Force build, plugin | Out-Null
go build -o build/presentation.exe ./examples/presentation
go run ./cmd/icepack -manifest examples/presentation/manifest.json -ui examples/provider-ui/dist -bin windows_amd64=build/presentation.exe -out plugin/presentation.zip
```

在 Linux 上构建时将对应参数改为 `-bin linux_amd64=build/presentation`。在控制器中扫描并启用 **Echo 工作台**。「主机概览」展示模拟 Hyper-V 主机信息、资源与最近活动；「虚拟机管理」可筛选和管理六台模拟虚拟机。电源状态保存在 `data/db/com.example.presentation/main.sqlite`。
