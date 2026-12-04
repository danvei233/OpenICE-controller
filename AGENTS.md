# OPENICE 项目约定

- 禁止在回答中使用“不是A而是B”这种句式，除非有绝对必要。
- 在回答中，禁止使用“不能/不等于/不把/不是/不能看作”等类似内容进行边界限定，除非我明确关心此处的边界。
- Go 服务的功能设计、架构审查和重构使用 `golang-clean-architecture`。来源：`saifoelloh/golang-best-practices-skill/clean-architecture`。现状与优先事项见 [架构审查](Agent/docs/architecture-review.md)。
- 插件开发者使用的 Gin handler、GORM 数据库和 go-plugin RPC 属于公开 SDK 契约。内核分层调整要保持这些接口，以及插件清单、管理 API 和已有数据的兼容性。
