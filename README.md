# 寒语馨面板 · 脚本仓库（jiaoben 分支）

寒语馨面板「软件商店」的**官方脚本仓库**。本分支只包含开发文档、应用清单和安装脚本——
面板从这里拉取清单，实现脚本更新与补充安装应用，**push 即生效**。

- 📖 开发文档（规范 / 操作手册 / 排错）：[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)
- 📦 应用清单（面板拉取入口）：[catalog.json](catalog.json)
- 🧰 完整示例（三种应用形态）：[docs/catalog.example.json](docs/catalog.example.json)

## 面板拉取地址

```
https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/catalog.json
```

面板内置默认源即此地址（软件商店 → 应用源 可查看/刷新）。CNB raw 直链对非默认分支
同样可用（2026-11-21 实测），因此本分支无需合并回 main。

## 目录结构

```
├── README.md                 # 本文件
├── catalog.json              # 应用清单
├── docs/
│   ├── DEVELOPMENT.md        # 开发文档（清单规范 / 脚本规范 / 操作手册 / 排错）
│   └── catalog.example.json  # script / compose / native 三种形态完整示例
└── scripts/                  # 安装脚本（文件名 = 清单 key）
    ├── hello-test.sh
    ├── system-tune.sh
    ├── nginx-log-clean.sh
    ├── bind-dns-panel.sh
    ├── disk-mount.sh
    └── java-env.sh
```

> DDNS-GO 为 `kind: "native"` 条目（二进制 + systemd 托管），直接定义在 catalog.json，无需脚本。

## 三步新增一个脚本应用

1. 在 `scripts/` 写 `<key>.sh`：bash + `set -e`，参数用 `{{key}}` 占位，必填参数自检，幂等。
2. 在 `catalog.json` 的 `apps` 追加一条登记（`kind: "script"`，`script` 填本分支 raw 直链）。
3. `git push origin jiaoben` → 面板「应用源刷新」（或等定时刷新）→ 商店出现 → 安装。

详细规范、模板与排错见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)。

## 当前应用一览

| key | 功能 | 参数 |
|---|---|---|
| hello-test | 连通性测试（无副作用） | note |
| system-tune | 时区 / Swap / 句柄 / 内核参数优化 | timezone, swap_size |
| nginx-log-clean | Nginx 日志按大小轮转与过期清理 | max_mb, keep_days |
| ddns-go-native | 多服务商动态域名解析（native·网页配置） | web_port, interval |
| bind-dns-panel | BIND DNS 运维面板（官方安装器部署，装后回显登录信息） | port, admin_pass |
| disk-mount | 硬盘挂载与持久化（空盘格式化 + fstab，自动区分发行版装工具） | disk, mount_point, fs_type, options |
| java-env | Java 运行环境 OpenJDK（清华 Temurin 优先/华为云回退/发行版兜底，多大版本共存） | java_major, set_default |
