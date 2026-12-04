# OPENICE Agent 与主控 Controller

把现有的本地插件框架整理为 `Agent/`，并在同一仓库新增 `Controller/`。管理员通过主控 Web 和 API 管理多台 Agent；实际资源操作由目标 Agent 执行。

主控的产品和技术基线见 随任务提供的《主控端架构设计与实现规范》；现有 Agent 能提供哪些操作，以仓库代码和联调结果为准。

## 已确定的范围

- `Agent/` 收纳现有 Go 内核、本地管理界面、插件 SDK、契约和示例；保留公开 SDK、管理 API、现有沙箱、已有数据、Air 与 Vite 开发入口的兼容性。
- `Controller/` 独立构建和部署。采用 Go Clean Architecture、Gin、validator、GORM，以及 React、TypeScript、Vite、shadcn/ui。按照设计支持 SQLite、MySQL 和 PostgreSQL，生产构建内嵌 Web，动态前端使用 Module Federation。
- 主控管理 Agent 连接、能力与资源、权限、任务和审计；按目标 Agent 的实际能力开放操作。保留主控插件、界面包和外部 API 扩展范围。侧边栏作为控制台主导航。
- 数据库文件集中存放，Agent 与 Controller 使用各自的运行目录，保留每个插件独立的数据目录。
- **首个里程碑以管理真实 Agent 为验收目标。** Echo 模拟 VM 可用于验证资源操作与任务状态的链路，界面和测试结果均标明其模拟来源。真实虚拟化平台接入安排在后续里程碑。
- **Controller 直接管理 Agent。** 分类层级用于组织真实 Agent，首版范围以单个 Controller 管理多个 Agent 为准。
- **首版提供分类树和标签。** 管理员可自由创建分类；同一个分类里可以同时放子分类和管理对象。分类和标签通过主控 Web 与 API 管理，成为后续筛选、资源组织和调度插件的基础。
- **两端共享现有插件运行时。** Agent 用微内核加载执行插件；Controller 的连接、权限、分类和任务保留在主控核心，共享运行时作为插件扩展层。两端分别维护自己的插件、契约、配置、日志与数据目录。

## 现有 Agent 能力

- [`internal/server/http.go`](../Agent/internal/server/http.go) 提供状态、插件和契约目录、插件与路由开关、配置、日志及 SSE。[`clientauth/token.go`](../Agent/clientauth/token.go) 提供绑定 HTTP 请求内容的短时加密凭证；[`cmd/openice/main.go`](../Agent/cmd/openice/main.go) 对非回环监听要求 TLS 和鉴权。
- [`Interface/vm_manager.json`](../Agent/Interface/vm_manager.json) 已定义虚拟机列表和电源操作。[`examples/presentation/lab.go`](../Agent/examples/presentation/lab.go) 的 Echo 工作台执行模拟虚拟机操作。真实虚拟化、创建、删除和端口映射的实现需要独立验证。
- [`internal/bootstrap/runtime.go`](../Agent/internal/bootstrap/runtime.go) 已把插件加载、沙箱进程、存储与日志组装在一起；[`internal/runtime/manager.go`](../Agent/internal/runtime/manager.go) 的运行时可注入存储和进程启动器。可在保留 `openice/sdk` 和插件协议的前提下提供公共运行时入口。

```mermaid
flowchart LR
    Browser["管理员 Web / 外部 API"] --> Controller["Controller：权限、分类、资源、任务"]
    Controller -->|"HTTPS + Agent 请求凭证"| Agent["Agent：插件、契约、操作执行"]
    Runtime["同一套 go-plugin 运行时"] -->|"主控插件扩展"| Controller
    Runtime -->|"执行插件宿主"| Agent
    Agent --> Provider["当前示例：Echo 模拟 VM"]
```

## 分类树（首版）

分组按管理员自己的业务命名，例如「华东 → 上海 → 机房 A」。同一层可以同时列出直属节点和子分组，点节点直接进入管理详情。建议每个节点有一个主要分组，可以附多个自定义标签，例如「生产」和「Hyper-V」，便于跨分组过滤。移动分组或节点后，已有连接和配置继续有效。

支持创建、改名、移动分组和重新归类节点。分组移动须防止循环；被占用的分组需要先显式迁出子分组和节点，再删除。分类关系与连接状态分别保存。

## 首个里程碑实施方案

1. **迁移被控端。** 将现有 Go 模块、Web、契约、SDK 与发布脚本整组移入 `Agent/`，保留 `module openice` 和 `openice` 启动方式。调整 Air、Vite、相对路径和忽略规则。旧数据库、插件、密钥继续由原运行目录持有，通过 `--home` 接续。用独立运行目录验证迁移前后的端口、命令、插件包和管理 API 兼容性。
2. **建立主控服务。** `Controller/` 使用独立 Go 模块与前端工程，采用 `delivery/infrastructure → application → domain` 的依赖方向。先实现管理员会话、机器 API 凭据、Agent 记录、审计和持久化任务。通过 GORM 适配层接入数据库，SQLite 默认放在主控运行目录的 `data/db/core/main.sqlite`。API 与嵌入式 Web 随同一主控可执行文件交付。
3. **联调真实 Agent。** Controller 主动连接管理员登记的 Agent 地址，HTTPS 验证证书，复用 `clientauth` 生成绑定请求的加密凭证。连接凭据加密保存，由主控后端使用。先读取状态、版本、契约及路由，再开放插件启停、handler 开关、配置读写和日志查看。现有 Agent 提供平台和版本；首版用主控分配的节点 ID 标识管理关系。离线、鉴权失败、协议不兼容和能力缺失分别呈现。后台定时同步，超时和并发有上限。
4. **交付后台操作链路。** shadcn/ui 侧栏提供概览、节点、任务与日志。节点页支持浏览分类树、归类和按标签过滤；节点详情使用真实 API。Echo VM 仅在发现相关能力时提供演示入口，并显示模拟标识。对不支持的操作，页面显示原因，API 返回明确的能力错误。
5. **接入共享运行时。** 保留 SDK 和 Go 模块标识，在现有运行时外提供一个小型公共入口。Agent 和 Controller 各自注入 Core 信息、实际路由与存储；两端的 Core 继续以 ID `0` 展示。Controller 通过自身适配层复用插件包、进程沙箱、契约、注册、启停和日志。主控插件如需访问节点或发起操作，经主控自己的授权用例开放；连接凭据由主控管理。用一个示例插件验证主控可以独立加载和停用插件；调度等主控专用扩展随对应业务接入。

## 首个里程碑验收

- 两个独立运行目录启动真实 Agent 实例。主控可登记并分别连接，重启后恢复登记信息；错误凭据和断线显示各自状态。
- 从主控页面修改指定 Agent 的示例插件配置或开关，在 Agent 原管理接口上观察到相同状态；插件目录、契约、路由及日志均来自所选节点。主控保留操作审计。
- 在父分组下同时放直属节点和子分组，移动一个节点并添加两个标签，用标签跨分组筛选；重启后树和归类保留。循环移动和删除非空分组返回明确错误。
- 主控运行时加载并停用真实示例插件，函数或 handler 随之可用和撤下；Agent 上同名插件的运行状态和数据保持独立。
- 如安装 Echo 实现，发起一次标记为模拟的开关机任务，核对 Agent 返回与任务结果。缺少能力的节点显示不可用。
- 运行两端的 Go 检查、前端构建和启动测试；验证旧 Agent 数据目录与独立主控 SQLite 路径。文档记录启动、接入和验收步骤。

## 后续里程碑

- 按主控架构规范继续实现资源归属、真实虚拟化平台、端口映射、资源用例和用户控制台，以及 MySQL、PostgreSQL 的实际验收。平台和测试环境在开始实机接入前确定。
- 主控专用插件的扩展属性、调度、自动化和六类动态界面包按规范后续交付。接入主控第三方插件前确认信任和隔离范围。首个里程碑以页面、按钮和 API 完成管理，命令面板留待后续决定。
