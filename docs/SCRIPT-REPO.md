# 脚本仓库（软件商店应用源）· 已迁移

寒语馨面板「软件商店」的官方脚本仓库已独立为 **`jiaoben` 分支**（孤儿分支，仅含开发文档 +
应用清单 + 安装脚本），**面板默认源直接指向该分支 raw，push 即生效**，无需合并回 main。

- 脚本仓库清单入口：<https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/catalog.json>
- 完整开发文档（清单规范 / 脚本编写规范 / 操作手册 / 排错）：见 jiaoben 分支
  `docs/DEVELOPMENT.md`（raw：<https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/docs/DEVELOPMENT.md>）

> 历史注记：早期文档认为「CNB raw 仅默认分支生效」——2026-11-21 实测
> `/-/git/raw/jiaoben/...` 返回 200，该结论有误，已纠正。面板自 v0.42.3 起默认源指向
> jiaoben 分支，并对旧安装自动迁移内置源地址；应用源自动同步：启动后首刷 +
> 每 30 分钟条件刷新（ETag / Last-Modified，仓库无更新时近乎零开销）+ 打开商店页兜底补刷；
> 清单更新后自动为脚本应用生成本地安装目录（`data/appstore/scripts/<key>/`）。
