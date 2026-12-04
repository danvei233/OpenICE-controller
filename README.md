# OPENICE

OPENICE 在同一仓库提供两个独立运行的程序：

| 目录 | 用途 | 启动文档 |
| --- | --- | --- |
| `Agent/` | 被控端：插件微内核、SDK 和本地工作台，保持原有 API 与数据兼容 | [Agent](Agent/README.md) |
| `Controller/` | 主控端：连接多台 Agent，按分组和标签管理节点、插件、配置、任务与日志 | [Controller](Controller/README.md) |

两端复用 `openice/pluginhost` 和 `openice/sdk`。各自拥有运行目录及插件注册表；SQLite 文件集中在各自运行目录的 `data/db/` 下。管理数据、插件数据库、密钥和运行日志均由部署目录持有。

从仓库根目录开发：

```sh
go test ./Agent/... ./Controller/...
npm --prefix Agent/web ci
npm --prefix Controller/web ci
```

现有 Agent 用原来的 `--home` 路径启动。旧工作目录中的数据、插件和证书无需随源码迁移。主控使用自己的 `--home`。

- [Agent / Controller 首个里程碑](docs/openice-agent-controller-brief.md)
- [Agent Go 架构审查](Agent/docs/architecture-review.md)
