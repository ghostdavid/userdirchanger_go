# 概况与交付

UserDirChanger v1.0.0 是原 PowerShell 项目的 Go + MyGo 原生 UI 重构版。原项目只读，所有源码、文档和构建输出均写入当前项目。交付包含中文界面、迁移、还原、状态查询、使用说明及 Windows x64 单 EXE 本地版本包。

迁移范围为桌面、文档、下载、音乐、图片和视频；不包含收藏夹。保留完整注册表备份、同名冲突备份、复制后删源和失败回滚等安全边界。项目许可证为 CC BY-NC-SA 4.0。

# 规则与限制

- 不运行原参考 EXE，不在开发或 UI 测试中执行真实迁移、还原、注册表导入或 Explorer 重启。
- 实际系统操作需要管理员权限。预检与状态查询只读；UI 确认不能替代核心服务的权限检查。
- 已有注册表备份、冲突备份和防删除标记不得覆盖。迁移只允许本地固定磁盘上的非根目录目标，禁止源目标重叠。
- MyGo 锁定为 `v1.0.0-beta.11`，Go 指令版本为 `1.27.4`；升级 MyGo 时按技能要求核对迁移文档和 API。
- 正式构建使用 `mygo_noinspector`、`mygo_nowebview`，不包含自动化插件或隔离测试后端。
- 构建后默认停止；只有用户明确要求时才运行应用或测试。UI 自动化仅使用 `e2e` 构建与 `USERDIRCHANGER_UI_TEST=1` 同时启用的隔离后端。
- 不为测试构造无关 EXE、不导入样本注册表、不修改原项目。未经用户要求不初始化 Git、提交或推送。

# 设计与决策

`internal/core` 拥有全部系统行为，`internal/uiapp` 只负责交互和状态。慢速 I/O 在 goroutine 中执行，通过 `ui.Context.Post` 更新信号；禁止从后台 goroutine 直接写信号或调用 `ui.Current()`。

迁移先快照 11 个注册表值并导出完整 `User Shell Folders`，再写新路径、建立逐项合并记录和 Robocopy 合并。全部复制成功后才改名并清理源目录。任何受保护阶段失败都按记录恢复源目录、目标原有项和注册表快照；已有目标目录不得整体清空。文件与目录同名时保留双方。

还原创建六类默认目录并导入完整备份，不自动搬回文件。Explorer 重启默认关闭；启用时，失败出口也要尝试恢复 Explorer。独立还原工具按文件名进入还原页签，成功后延时自删除。

`Build.ps1` 是唯一正式打包入口，统一校验版本和 `requireAdministrator` 清单，使用 `rsrc` 嵌入资源。许可证和第三方声明同时随包保存并内嵌到关于窗口。

# 资料地图

```text
.
├── main.go                       # 应用入口、后端选择与内嵌许可
├── automation_e2e.go             # e2e 专用 automation 插件引入
├── test_backend_default.go       # 正式构建的隔离后端空实现
├── test_backend_e2e.go           # 内存 UI 测试后端
├── Build.ps1                     # Windows x64 单 EXE 构建入口
├── go.mod / go.sum               # Go、MyGo 与构建工具版本
├── mygo.json                     # 应用名称、标识和版本
├── README.md                     # 普通用户使用与构建说明
├── ARCHITECTURE.md               # 模块、事务和线程设计
├── LICENSE                       # CC BY-NC-SA 4.0 完整条款
├── THIRD_PARTY_NOTICES.md        # 第三方声明
├── resources/
│   └── app.manifest              # 管理员权限与 DPI 清单
└── internal/
    ├── buildinfo/                # 版本与构建标识
    ├── core/                     # 预检、注册表、迁移、还原和进程
    └── uiapp/                    # MyGo 信号、后台任务与原生界面
```
