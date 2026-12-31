# 动态模型目录

在模型目录的 Provider inventory 中可以查看所有提供商、各密钥的同步状态、模型价格分类及未启用原因。没有模型列表接口的适配器仅显示本地条目。只有符合免费策略的聊天模型才会自动加入路由。

默认在启动、添加密钥和每天定时同步。设置 BUILTIN_MODEL_DISCOVERY=manual 可以手动刷新，设为 off 可以关闭。同步失败时保留上次成功的快照。

[配置、过滤规则和 API 说明（英文）](../../en/architecture/05-catalog-sync.md)
