# 项目修改层

`overlays/<feature>` 在**官方底包 + 官方热更新**之后应用，是唯一允许覆盖官方
内容的位置。每个 feature 独立目录，构建器按 manifest 启用。

当前：

- `singleplayer/src/app/views/UpdateLayer.lua`：官方 Lua 明文源；构建时由
  `tools/luacrypt` 加密并替换 `canUpdate` 分支，用于尝试关闭单机更新检查。
  注意：真机仍观察到更新入口，说明 native/Java 层还有独立路径，见
  [`docs/android-build-pipeline.md`](../docs/android-build-pipeline.md)。

约定：

- 只放**差异源文件**，不放完整官方包或热更新缓存；
- 不直接改 `template/src`；
- 新增 feature 时在构建 manifest 中显式启用，不和官方层混在一起。
