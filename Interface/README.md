# 插件类型
每份 JSON 文件定义一种类型，文件名对应类型名称。routes 按 HTTP 方法和 Gin 路径匹配，functions 按函数名匹配。所有插件必须声明 plugin：GET /info 和 info 函数返回插件元数据。可在运行目录的 Interface/ 增加其他契约，内核启动时加载。内置 plugin 契约固定。
