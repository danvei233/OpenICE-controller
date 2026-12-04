# OPENICE Controller

主控通过网页和 API 连接真实 Agent。节点管理支持嵌套分组、移动分组与节点、自定义标签、按子树和标签筛选，以及连接测试。节点详情可查插件、路由、函数、契约、配置和日志。远程写操作进入有界任务队列；同一节点的操作按顺序执行，审计记录操作者、目标与结果。

## 启动

在仓库根目录执行。Windows 在输出文件名后加 `.exe`：

```sh
npm --prefix Controller/web ci
npm --prefix Controller/web run build
go build -o Controller/controller ./Controller/cmd/controller
./Controller/controller serve --listen 127.0.0.1:18830 --home ./Controller/.local
```

浏览器访问 `http://127.0.0.1:18830/`。本机默认使用账号 `admin`、密码 `change-me`。设置环境变量 `OPENICE_CONTROLLER_PASSWORD` 可更换密码；远程监听必须设置不同的密码，并传入 `--tls-cert`、`--tls-key`。机器接口继续使用 `<home>/data/private/controller-api.key`，请求头为 `Authorization: Bearer <key>`。`--no-web` 可仅提供 API；`--probe-interval 30s` 可调整后台探测频率，`0s` 关闭周期探测。

前端热更新：`npm --prefix Controller/web run dev`，打开 `http://127.0.0.1:5174/`。Vite 代理向 `127.0.0.1:18830`。从 `Controller/` 执行 `air` 可热重载后端。Controller 源码构建使用同一仓库的 `../Agent`。

## 接入 Agent

1. 在节点机器执行 `openice serve --home <agent-home> --listen <ip>:18820 --tls-cert <cert.pem> --tls-key <key.pem>`。证书需覆盖主控填写的域名或 IP。
2. 在主控「宿主机」新增节点，填入 HTTPS 地址和 Agent 的 `<agent-home>/data/private/admin.key`。私有 CA 时粘贴 CA PEM；公共 CA 可留空。
3. 测试连接并查看节点目录。更改配置、插件状态或路由开关后，在任务页查看结果。

连接密钥和排队操作的正文加密保存。备份主控时，同时保管数据库与 `controller-seal.key`。运行中断且结果待确认的写操作会标为「待核对」，可检查 Agent 的实际状态。Echo 工作台启用后有明确标为模拟的 VM 演示；真实虚拟化、端口映射、MySQL/PostgreSQL 联合验收和动态主题安排在后续里程碑。

## 虚拟机控制台与后台页签

在「宿主机 → 虚拟机」点一台实例的「管理」，即可打开独立的控制台页签。后台保留已打开的页面，切换时保留当前筛选；刷新浏览器后可恢复该窗口的页签。用页签上的关闭按钮或右侧菜单整理页面。

实例控制台可以查看状态、系统、处理器、内存、磁盘和最近操作。管理员可点「用户访问链接」，默认生成只读链接，也可单独允许电源操作。用户打开链接后直接进入该实例控制台。链接仅授权一台实例，1 小时到期；当前有效链接可在后台撤销，Controller 重启或该 Agent 的连接凭据更新后失效。分享时请从用户可访问的 Controller HTTPS 地址生成链接。本机回环和 Vite 地址仅用于本机预览。

实例控制台布局参考 [MMUI](https://github.com/danvei233/MMUI) 的概览及电源管理，使用本项目的 React 和 shadcn/ui 重新实现。后台跨路由页签移植自 [Ell Admin](https://github.com/A3S-Lab/ell/blob/8343d071647ae1c5e98125bfea32005570de93b9/src/components/custom/navbar.tsx)，保留了 [MIT 许可](web/public/licenses/ell-admin.txt)。

## 主控插件

把兼容的零压缩 ZIP 放在 `<home>/plugin/`，契约放在 `<home>/Interface/`，在「主控插件」扫描并启用。基础 `plugin` 契约内置。主控使用相同的 `openice/sdk`、运行时和沙箱。Core 显示为 ID `0`；插件可以发布鉴权后的 JSON API `/p/<包名>/…`，独占契约路由位于 `/c/…`。主控和 Agent 可运行同一个包，开关、配置和数据库仍各自独立。

主控数据库：`<home>/data/db/core/main.sqlite`。各插件数据库：`<home>/data/db/<包名>/main.sqlite`。

## 验证

```sh
go test ./Agent/... ./Controller/...
go vet ./Agent/... ./Controller/...
npm --prefix Controller/web run build
```

浏览器测试先在 `Controller/web` 执行 `npx playwright install chromium`，再执行 `npm test`。也可将 `OPENICE_TEST_BROWSER` 设为本机 Edge 或 Chromium 的可执行文件路径。

真实二进制联调：设定 `OPENICE_TEST_AGENT` 和 `OPENICE_TEST_CONTROLLER` 为两个可执行文件的绝对路径，`OPENICE_TEST_BUNDLES` 指向含 `provider.zip`、`consumer.zip` 的目录（可用 [Agent 发布脚本](../Agent/scripts/release.ps1) 生成）。同目录有 `presentation.zip` 时还验证 Echo 模拟 VM。

```sh
go test -count=1 -run TestRealControllerAndTwoAgents -v ./Controller/integration
```

测试在临时目录启动两个 Agent 和一个 Controller，校验私有 CA、真实沙箱插件、远程配置及路由开关，以及 Controller 重启后的持久化。Echo 演示包含读取虚拟机列表和模拟开机。测试结束后回收进程。本次在 Windows 完成实机联调，在 Linux amd64 完成交叉构建。
