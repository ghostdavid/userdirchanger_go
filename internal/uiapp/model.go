package uiapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"userdirchanger_go/internal/core"
)

type Options struct {
	RestoreMode bool
	LicenseText string
	NoticesText string
}

type Model struct {
	backend core.Backend
	options Options
	window  *mygo.Window

	tab              *ui.Signal[int]
	sourceRoot       *ui.Signal[string]
	targetRoot       *ui.Signal[string]
	backupPath       *ui.Signal[string]
	restoreRoot      *ui.Signal[string]
	restartExplorer  *ui.Signal[bool]
	isAdmin          *ui.Signal[bool]
	busy             *ui.Signal[bool]
	planLoading      *ui.Signal[bool]
	statusLoading    *ui.Signal[bool]
	planReady        *ui.Signal[bool]
	plans            *ui.Signal[[]core.FolderPlan]
	statuses         *ui.Signal[[]core.FolderStatus]
	logs             *ui.Signal[[]core.LogEvent]
	statusMessage    *ui.Signal[string]
	errorMessage     *ui.Signal[string]
	confirmOpen      *ui.Signal[bool]
	confirmAck       *ui.Signal[bool]
	pendingAction    *ui.Signal[int]
	confirmText      *ui.Signal[string]
	aboutOpen        *ui.Signal[bool]
	planGeneration   int
	statusGeneration int
}

func NewModel(backend core.Backend, options Options) *Model {
	profileRoot := backend.DefaultProfileRoot()
	targetRoot := `D:\UserData`
	if options.RestoreMode {
		if exe, err := os.Executable(); err == nil {
			targetRoot = filepath.Dir(exe)
		}
	}
	m := &Model{
		backend: backend, options: options,
		tab: ui.NewSignal(0), sourceRoot: ui.NewSignal(profileRoot),
		targetRoot: ui.NewSignal(targetRoot), backupPath: ui.NewSignal(filepath.Join(targetRoot, core.BackupFileName)),
		restoreRoot: ui.NewSignal(profileRoot), restartExplorer: ui.NewSignal(false),
		isAdmin: ui.NewSignal(backend.IsAdministrator()), busy: ui.NewSignal(false),
		planLoading: ui.NewSignal(false), statusLoading: ui.NewSignal(false), planReady: ui.NewSignal(false),
		plans:         ui.NewSignalFunc([]core.FolderPlan(nil), func(_, _ []core.FolderPlan) bool { return false }),
		statuses:      ui.NewSignalFunc([]core.FolderStatus(nil), func(_, _ []core.FolderStatus) bool { return false }),
		logs:          ui.NewSignalFunc([]core.LogEvent(nil), func(_, _ []core.LogEvent) bool { return false }),
		statusMessage: ui.NewSignal("就绪"), errorMessage: ui.NewSignal(""),
		confirmOpen: ui.NewSignal(false), confirmAck: ui.NewSignal(false), pendingAction: ui.NewSignal(0),
		confirmText: ui.NewSignal(""), aboutOpen: ui.NewSignal(false),
	}
	if options.RestoreMode {
		m.tab.Set(1)
	}
	return m
}

func (m *Model) SetWindow(window *mygo.Window) { m.window = window }

func (m *Model) InvalidatePlan() {
	m.planReady.Set(false)
	m.plans.Set(nil)
}

func (m *Model) TargetChanged(newValue, oldValue string) {
	m.InvalidatePlan()
	oldDefault := filepath.Join(oldValue, core.BackupFileName)
	if strings.TrimSpace(m.backupPath.Peek()) == "" || m.backupPath.Peek() == oldDefault {
		m.backupPath.Set(filepath.Join(newValue, core.BackupFileName))
	}
}

func (m *Model) Preflight() {
	if m.busy.Peek() {
		return
	}
	source := strings.TrimSpace(m.sourceRoot.Peek())
	target := strings.TrimSpace(m.targetRoot.Peek())
	if source == "" || target == "" {
		m.InvalidatePlan()
		m.errorMessage.Set("源用户目录和目标根目录均不能为空")
		m.statusMessage.Set("预检未通过")
		return
	}
	c := ui.Current()
	m.planGeneration++
	generation := m.planGeneration
	m.planLoading.Set(true)
	m.planReady.Set(false)
	m.errorMessage.Set("")
	m.statusMessage.Set("正在执行只读预检…")
	go func() {
		plans, err := m.backend.Plan(context.Background(), source, target)
		c.Post(func() {
			if generation != m.planGeneration {
				return
			}
			m.planLoading.Set(false)
			if err != nil {
				m.plans.Set(nil)
				m.planReady.Set(false)
				m.errorMessage.Set(err.Error())
				m.statusMessage.Set("预检未通过")
				return
			}
			m.plans.Set(plans)
			m.planReady.Set(true)
			m.statusMessage.Set(fmt.Sprintf("预检通过：已检查 %d 类用户文件夹，未修改系统", len(plans)))
		})
	}()
}

func (m *Model) RefreshStatus() {
	if m.statusLoading.Peek() {
		return
	}
	c := ui.Current()
	m.statusGeneration++
	generation := m.statusGeneration
	m.statusLoading.Set(true)
	go func() {
		rows, err := m.backend.Status(context.Background())
		c.Post(func() {
			if generation != m.statusGeneration {
				return
			}
			m.statusLoading.Set(false)
			if err != nil {
				m.errorMessage.Set(err.Error())
				m.statusMessage.Set("状态读取失败")
				return
			}
			m.statuses.Set(rows)
			m.statusMessage.Set("当前用户文件夹状态已刷新")
		})
	}()
}

func (m *Model) RequestMigrate() {
	if !m.planReady.Peek() || m.busy.Peek() {
		m.statusMessage.Set("请先完成只读预检")
		return
	}
	if !m.isAdmin.Peek() {
		m.errorMessage.Set("迁移需要管理员权限，请以管理员身份重新启动程序")
		return
	}
	m.pendingAction.Set(1)
	m.confirmAck.Set(false)
	m.confirmText.Set(fmt.Sprintf(
		"目标位置：%s\n\n将更新桌面、文档、下载、音乐、图片和视频的注册表路径，合并源目录与目标目录。全部复制成功后删除源目录；同名目标项会保存到冲突备份。\n\n收藏夹不会变更。还原不会自动搬回文件。",
		m.targetRoot.Peek()))
	m.confirmOpen.Set(true)
}

func (m *Model) RequestRestore() {
	if m.busy.Peek() {
		return
	}
	if !m.isAdmin.Peek() {
		m.errorMessage.Set("还原需要管理员权限，请以管理员身份重新启动程序")
		return
	}
	if strings.TrimSpace(m.backupPath.Peek()) == "" || strings.TrimSpace(m.restoreRoot.Peek()) == "" {
		m.errorMessage.Set("备份文件和恢复位置均不能为空")
		return
	}
	m.pendingAction.Set(2)
	m.confirmAck.Set(false)
	m.confirmText.Set(fmt.Sprintf(
		"备份文件：%s\n恢复位置：%s\n\n将创建六类默认用户目录，并导入备份中的 User Shell Folders 设置。不会清空已有目录，也不会自动搬回用户文件。",
		m.backupPath.Peek(), m.restoreRoot.Peek()))
	m.confirmOpen.Set(true)
}

func (m *Model) ConfirmOperation() {
	if !m.confirmAck.Peek() || m.busy.Peek() {
		return
	}
	action := m.pendingAction.Peek()
	m.confirmOpen.Set(false)
	m.runOperation(action)
}

func (m *Model) runOperation(action int) {
	c := ui.Current()
	m.busy.Set(true)
	m.errorMessage.Set("")
	m.statusMessage.Set("正在执行，请保持程序运行…")
	m.appendLog(core.LogEvent{Level: core.LogInfo, Message: "———————— 开始新的操作 ————————"})
	migrateOptions := core.MigrateOptions{
		SourceRoot: m.sourceRoot.Peek(), TargetRoot: m.targetRoot.Peek(), BackupPath: m.backupPath.Peek(),
		RestartExplorer: m.restartExplorer.Peek(),
	}
	restoreOptions := core.RestoreOptions{
		BackupPath: m.backupPath.Peek(), ProfileRoot: m.restoreRoot.Peek(),
		RestartExplorer: m.restartExplorer.Peek(), RestoreTool: m.options.RestoreMode,
	}
	go func() {
		var result core.Result
		var err error
		if action == 1 {
			result, err = m.backend.Migrate(context.Background(), migrateOptions, func(event core.LogEvent) {
				c.Post(func() { m.appendLog(event) })
			})
		} else {
			result, err = m.backend.Restore(context.Background(), restoreOptions, func(event core.LogEvent) {
				c.Post(func() { m.appendLog(event) })
			})
		}
		c.Post(func() {
			m.busy.Set(false)
			if err != nil {
				m.errorMessage.Set(err.Error())
				m.statusMessage.Set("操作失败，请查看运行日志")
				m.appendLog(core.LogEvent{Level: core.LogError, Message: err.Error()})
				return
			}
			for _, warning := range result.Warnings {
				m.appendLog(core.LogEvent{Level: core.LogWarning, Message: warning})
			}
			if result.BackupPath != "" {
				m.backupPath.Set(result.BackupPath)
			}
			if action == 1 {
				m.statusMessage.Set("迁移完成；建议重新登录或重启系统")
			} else {
				m.statusMessage.Set("注册表还原完成；请手动搬回用户文件")
			}
			m.InvalidatePlan()
		})
	}()
}

func (m *Model) appendLog(event core.LogEvent) {
	if event.Time.IsZero() {
		event.Time = time.Now()
	}
	rows := append(append([]core.LogEvent(nil), m.logs.Peek()...), event)
	if len(rows) > 2000 {
		rows = append([]core.LogEvent(nil), rows[len(rows)-2000:]...)
	}
	m.logs.Set(rows)
}

func (m *Model) ClearLogs() { m.logs.Set(nil) }

func (m *Model) CopyLogs() {
	ui.Current().Clipboard().SetText(formatLogs(m.logs.Peek()))
	m.statusMessage.Set("运行日志已复制")
}

func formatLogs(rows []core.LogEvent) string {
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "[%s] [%s] %s\n", row.Time.Format("15:04:05"), row.Level, row.Message)
	}
	return b.String()
}

func (m *Model) BrowseFolder(target *ui.Signal[string], title string) {
	c := ui.Current()
	window := m.window
	defaultPath := target.Peek()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window, Title: title, DefaultPath: defaultPath, Directory: true,
		})
		c.Post(func() {
			if err != nil {
				m.errorMessage.Set("选择目录失败：" + err.Error())
				return
			}
			if len(paths) > 0 {
				target.Set(paths[0])
			}
		})
	}()
}

func (m *Model) BrowseBackup() {
	c := ui.Current()
	window := m.window
	defaultPath := m.backupPath.Peek()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window, Title: "选择注册表备份", DefaultPath: defaultPath,
			Filters: []mygo.FileFilter{{Name: "注册表备份", Extensions: []string{"reg"}}},
		})
		c.Post(func() {
			if err != nil {
				m.errorMessage.Set("选择备份文件失败：" + err.Error())
				return
			}
			if len(paths) > 0 {
				m.backupPath.Set(paths[0])
			}
		})
	}()
}
