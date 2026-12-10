# 架构

## 概览

UserDirChanger v5.0.0 将 PowerShell 终端实现迁移为 Go + MyGo 原生 UI。界面、迁移事务和 Windows 系统访问分层，正式程序不依赖 PowerShell、WebView2 或第三方运行时。

## 模块

- `main.go`：选择正式或隔离测试后端，识别独立还原工具文件名，创建主窗口；嵌入许可证与第三方声明。
- `internal/uiapp/`：三个页签、路径与状态信号、只读预检、确认对话框、后台任务和日志展示。信号只在主线程更新，慢速 I/O 在 goroutine 中执行，通过 `ui.Context.Post` 回到主线程。
- `internal/core/types.go`：六类目录定义、11 个注册表值名称、选项、结果、日志和后端接口。收藏夹不在共享定义中。
- `internal/core/service_windows.go`：固定磁盘与目录预检、状态读取、注册表原始类型快照及恢复。
- `internal/core/migrate_windows.go`：恢复资源、完整备份、逐项合并、冲突备份、复制后删源和失败回滚。
- `internal/core/restore_windows.go`：恢复目录、导入完整备份、Explorer 停止与重启、独立工具延时自删除。
- `internal/core/process_windows.go`：隐藏控制台子进程窗口，流式读取并解码 Windows 原生命令输出。
- `internal/buildinfo/`：统一版本和本地构建标识。
- `resources/app.manifest`：DPI、通用控件、UTF-8 活动代码页和 `requireAdministrator`。

## 迁移事务

```text
只读预检与管理员检查
  → 目标磁盘唯一临时目录权限测试
  → 11 个注册表值的原始类型快照
  → 创建目标根目录、防删除标记和独立还原工具
  → 导出完整 User Shell Folders，已有备份另存时间戳副本
  → 写入六类目录的 11 个 REG_EXPAND_SZ 值
  → 建立逐项合并记录并保存同名目标项
  → Robocopy /E /IS /COPY:DAT /DCOPY:T /XJ 合并
  → 全部复制成功后把源目录改名为同卷回滚副本
  → 全部改名成功后删除回滚副本
  → 保留非空冲突备份，按选项重启 Explorer
```

注册表开始写入前即进入回滚保护范围。写值、合并、复制或改名失败时，按逆序恢复已经暂存的源目录；按逐项记录移除本次新增目标项并恢复原目标项；最后恢复注册表快照。回滚错误与原始错误共同报告，不覆盖原始原因。

目标目录在事务开始前不存在且由本次创建时，回滚可删除整个新建目录。已有目标目录只处理记录中的项目，避免误删目标独有内容。文件与文件冲突先复制原目标文件；文件与目录类型冲突先把原目标项移动到冲突备份。

## 还原

还原验证 `.reg` 文件和恢复根目录，创建六类默认目录，调用 `regedit.exe /S` 导入完整备份。它不移动用户文件。若启用 Explorer 重启，进入操作后停止 Explorer，并在成功或失败的出口确保尝试重新启动。独立还原工具只在成功后启动延时自删除。

## 界面与权限

预检和状态查询保持只读。迁移按钮依赖有效预检和管理员状态；实际迁移与还原均要求用户在对话框中勾选风险确认。源或目标路径变化会使旧预检失效。正式 EXE 的清单请求管理员权限，核心服务仍独立检查权限，避免仅依赖 UI。

日志保留最近 2000 条，防止 Robocopy 输出无限增长。界面不显示虚假的精确进度；后台工作期间使用不确定进度指示并禁用危险操作。

## 构建与自动化边界

`Build.ps1` 是唯一正式打包入口。它核对 `internal/buildinfo/VERSION`、`mygo.json` 和清单版本，使用锁定的 `rsrc` 生成 `.syso`，再以 `mygo_noinspector`、`mygo_nowebview` 标签构建单 EXE。临时资源文件在构建结束后清理。

`e2e` 标签单独引入 MyGo automation 插件和隔离后端。只有同时满足 `e2e` 构建与 `USERDIRCHANGER_UI_TEST=1` 环境变量时才使用隔离后端；正式构建不包含该后端或自动化插件。隔离后端只生成内存中的计划、状态和日志，不访问真实迁移功能。
