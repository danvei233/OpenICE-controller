# OPENICE Go 架构审查

审查基线：OPENICE `b9e8231`。依据：`golang-clean-architecture` v2.1.0，上游提交 `c77428850ef1ec94ef4e4bb2f34f0708aa52df29`。检查了内核、HTTP 管理入口、鉴权、插件包、SDK 和示例的 Go 导入关系与调用点。

| 优先级 / 规则 | 证据与影响 | 建议及验收 |
| --- | --- | --- |
| 1 · `arch-domain-import-infra`、`arch-usecase-orchestration` | `internal/runtime/manager.go` 的 `plan` 从含 ZIP、Gin 路由树和沙箱进程的 `entry` 读取版本、依赖和运行状态。`TestDependencies` 只验证图算法，也要组装 Manager、Archive 和 SDK Manifest。 | 先提取插件依赖排序为独立领域函数。输入只含包名、版本约束、运行状态及失效原因，输出需启动的包名序列。领域测试覆盖缺失依赖、版本冲突、循环、已运行节点和确定性顺序；用已有真实插件测试验证适配。 |
| 2 · `high-constructor-creates-deps`、`arch-concrete-dependency` | `runtime.Open` 同时打开 SQLite、执行迁移、创建日志、扫描目录；`Manager.start` 直接创建沙箱并进行 SDK 握手。生命周期失败路径因此需要真实文件、数据库或进程才能覆盖。 | 在 `cmd/openice` 的启动组装阶段建立存储和进程适配器。由生命周期用例定义并接收所需能力，保留启用/停用事务的原子边界。用替身模拟“依赖启动成功、目标握手失败”，验证只回滚本次启动的插件。 |
| 3 · `high-business-logic-handler` | `internal/server/http.go` 的 `GET /routes`、`GET /functions` 在 Gin handler 内决定什么叫“当前可用”。其他消费者若需要同一结论，就要复制运行状态和路由开关判定。 | 由目录查询用例返回已声明和当前可用的结果，HTTP 层负责路径展示及序列化。验证停用插件、单独关闭 handler、依赖掉线三种状态。 |
| 4 · `arch-concrete-dependency`、`arch-interface-segregation` | `internal/auth/auth.go` 的 `Verify` 直接向 GORM 写重放记录；构造器还执行迁移。校验规则和一次性凭证的持久化策略绑在同一个类型里。 | 鉴权消费者定义原子消费操作，由 SQLite 唯一键实现；保留数据库异常时拒绝请求、并发同一凭证只成功一次、重启后仍拒绝重放的验收。 |

现有设计值得保留的地方：`enable` 和 `Disable` 已经由生命周期操作决定事务范围；`internal/sandbox` 封装了平台实现；插件 SDK 暴露 Gin 和 GORM 符合产品约定。上述优先级针对内核维护和测试成本，发布包继续对应审查基线。

## 本轮落实
- 依赖排序移至 internal/domain/plugin；由纯领域测试覆盖共享依赖、确定性顺序、缺失、版本冲突、循环和失效节点。
- internal/bootstrap 组装存储与进程适配器。runtime 只通过 Store、StateTx、Launcher 和 Process 管理生命周期；握手或注册失败会释放本次启动的进程，保留已在运行的依赖。
- 目录查询由 runtime 的 Routes、Functions 统一判断开关和可用状态。HTTP 直接交付这两个读模型，控制器的能力目录使用同一 API。
- auth 定义 ReplayStore，storage 负责 SQLite 原子消费。保持旧表兼容，覆盖并发重放、重启后的重复请求与存储故障。
