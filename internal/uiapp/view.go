package uiapp

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"userdirchanger_go/internal/buildinfo"
	"userdirchanger_go/internal/core"
)

var (
	fill         = s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(16, 20), s.Gap(16))
	card         = s.Of(s.Width(s.Fill), s.Padding(16), s.Gap(12), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10))
	muted        = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	fieldLabel   = s.Of(s.Width(92), s.NoShrink(true), s.FontSize(13))
	pathInput    = s.Of(s.Grow(1), s.MinWidth(0))
	columnHeader = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
)

func (m *Model) View() {
	c := ui.Current()
	ui.Watch(m.sourceRoot.Get, func(_, _ string) { m.InvalidatePlan() })
	ui.Watch(m.targetRoot.Get, m.TargetChanged)
	ui.OnCleanup(func() {
		m.planGeneration++
		m.statusGeneration++
	})
	c.Post(func() {
		m.Preflight()
		m.RefreshStatus()
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		m.titleBar()
		ui.Column().Style(fill).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(8), s.Background(s.Palette.Warning.Alpha(0.12)), s.Radius(8)).Children(func() {
				ui.Text("实际迁移会更改注册表、合并并删除源目录。请先预检、关闭占用用户文件的程序，并确认备份可用。").Style(s.FontSize(12), s.Grow(1))
			})
			tabs := ui.Tabs(m.tab, "迁移", "还原", "当前状态")
			tabs.Choice(0).Key("tab-migrate")
			tabs.Choice(1).Key("tab-restore")
			tabs.Choice(2).Key("tab-status")
			ui.TabPanels(m.tab, m.migrationPane, m.restorePane, m.statusPane).Style(s.Grow(1), s.MinHeight(0))
			m.logPane()
			m.footer()
		})
	})
	m.confirmDialog()
	m.aboutDialog()
}

func (m *Model) titleBar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Label("应用标题栏").Key("app-titlebar").Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(
			s.Width(s.Fill), s.Height(max(44, b.Height)), s.NoShrink(true),
			s.Padding(0, b.Right, 0, max(12, b.Left)), s.Gap(9), s.Align(s.Center),
			s.Background(s.Palette.Surface),
		)
	})).Children(func() {
		if m.options.TitleIcon != nil {
			ui.Image(m.options.TitleIcon).Fit(ui.Contain).Style(s.Width(24), s.Height(24), s.NoShrink(true))
		}
		ui.Text("UserDirChanger").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true))
	})
}

func (m *Model) footer() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Justify(s.End)).Children(func() {
		ui.Text(func() string {
			if m.isAdmin.Get() {
				return "管理员权限"
			}
			return "权限不足"
		}).Style(s.Dynamic(func() s.Attr {
			color := s.Palette.Success
			if !m.isAdmin.Get() {
				color = s.Palette.Danger
			}
			return s.Of(s.FontSize(12), s.TextColor(color), s.AlignSelf(s.Center))
		}))
		ui.Button("关于").Key("about").OnClick(func() { m.aboutOpen.Set(true) })
	})
}

type planColumnWidths struct {
	folder      float32
	source      float32
	destination float32
	status      float32
}

func measurePlanColumns(c *ui.Context, plans []core.FolderPlan) planColumnWidths {
	widths := planColumnWidths{folder: 48, source: 160, destination: 160, status: 64}
	measure := func(text string, attr s.Attr) float32 {
		return float32(math.Ceil(float64(c.ShapeText(text, s.Of(attr, s.SingleLine(true)), 0).Width + 12)))
	}
	widths.folder = max(widths.folder, measure("文件夹", columnHeader))
	widths.source = max(widths.source, measure("源目录", columnHeader))
	widths.destination = max(widths.destination, measure("目标目录", columnHeader))
	widths.status = max(widths.status, measure("状态", columnHeader))
	for _, plan := range plans {
		widths.folder = max(widths.folder, measure(plan.Definition.Name, s.Attr{}))
		widths.source = max(widths.source, measure(plan.Source, s.FontSize(12)))
		widths.destination = max(widths.destination, measure(plan.Destination, s.FontSize(12)))
		widths.status = max(widths.status, measure(planState(plan), muted))
	}
	return widths
}

func planColumnWidth(widths *ui.Memo[planColumnWidths], column func(planColumnWidths) float32) s.Attr {
	return s.Dynamic(func() s.Attr { return s.Width(column(widths.Get())) })
}

func planState(plan core.FolderPlan) string {
	state := "新建目标"
	if plan.TargetExisted {
		state = "合并已有"
	}
	if !plan.SourceExists {
		state += " / 源缺失"
	}
	return state
}

func (m *Model) migrationPane() {
	c := ui.Current()
	widths := ui.NewMemo(func() planColumnWidths { return measurePlanColumns(c, m.plans.Get()) })
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Column().Style(card).Children(func() {
			ui.Text("迁移设置").Style(s.FontSize(17), s.FontWeight(s.Semibold))
			m.pathField("源用户目录", m.sourceRoot, "source-root", "选择源用户目录", true)
			m.pathField("目标根目录", m.targetRoot, "target-root", "选择目标根目录", true)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text("备份文件").Style(fieldLabel)
				ui.TextInput(m.backupPath).Label("迁移注册表备份文件").Key("backup-path").Style(pathInput)
				ui.Button("选择…").Key("browse-migration-backup").Disabled(m.busy.Get).OnClick(m.BrowseBackup)
			})
			ui.Checkbox(m.restartExplorer, "完成后重启 Windows Explorer（默认关闭）").Key("restart-explorer-migrate").Disabled(m.busy.Get)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("刷新只读预检").Key("preflight").Disabled(func() bool { return m.busy.Get() || m.planLoading.Get() }).OnClick(m.Preflight)
				ui.PrimaryButton("开始迁移…").Key("start-migrate").Disabled(func() bool {
					return m.busy.Get() || !m.planReady.Get() || !m.isAdmin.Get()
				}).OnClick(m.RequestMigrate)
			})
		})
		ui.Column().Style(card).Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("迁移计划").Style(s.FontSize(17), s.FontWeight(s.Semibold))
				ui.Text("预检只读取路径与注册表；已有非空目标目录将直接合并，目标独有文件保持原位。").Style(muted)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0, 8)).Children(func() {
					ui.Text("文件夹").Style(columnHeader, planColumnWidth(widths, func(w planColumnWidths) float32 { return w.folder }), s.NoShrink(true), s.SingleLine(true))
					ui.Text("源目录").Style(columnHeader, planColumnWidth(widths, func(w planColumnWidths) float32 { return w.source }), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					ui.Text("目标目录").Style(columnHeader, planColumnWidth(widths, func(w planColumnWidths) float32 { return w.destination }), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					ui.Text("状态").Style(columnHeader, planColumnWidth(widths, func(w planColumnWidths) float32 { return w.status }), s.NoShrink(true), s.SingleLine(true))
				})
				ui.For(m.plans, func(plan core.FolderPlan) string { return plan.Definition.ID }, func(plan core.FolderPlan) {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(6, 8), s.Background(s.Palette.Background), s.Radius(5)).Children(func() {
						ui.Text(plan.Definition.Name).Style(planColumnWidth(widths, func(w planColumnWidths) float32 { return w.folder }), s.NoShrink(true), s.SingleLine(true))
						ui.Text(plan.Source).Style(s.FontSize(12), planColumnWidth(widths, func(w planColumnWidths) float32 { return w.source }), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(plan.Source)
						ui.Text(plan.Destination).Style(s.FontSize(12), planColumnWidth(widths, func(w planColumnWidths) float32 { return w.destination }), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(plan.Destination)
						ui.Text(planState(plan)).Style(muted, planColumnWidth(widths, func(w planColumnWidths) float32 { return w.status }), s.NoShrink(true), s.SingleLine(true))
					})
				})
			})
			ui.Show(func() bool { return len(m.plans.Get()) == 0 && !m.planLoading.Get() }, func() {
				ui.Text("填写路径后点击“刷新只读预检”。").Style(muted)
			})
		})
		m.errorBanner()
	})
}

func (m *Model) restorePane() {
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			ui.Column().Style(card).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text("还原设置").Style(s.FontSize(17), s.FontWeight(s.Semibold))
					ui.Text("还原只创建默认目录并恢复注册表路径，不会自动搬回用户文件。请先确认备份属于当前 Windows 用户。").Style(muted)
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Text("备份文件").Style(fieldLabel)
					ui.TextInput(m.backupPath).Label("还原注册表备份文件").Key("restore-backup-path").Style(pathInput)
					ui.Button("选择…").Key("browse-restore-backup").Disabled(m.busy.Get).OnClick(m.BrowseBackup)
				})
				m.pathField("恢复位置", m.restoreRoot, "restore-root", "选择恢复用户目录", true)
				ui.Checkbox(m.restartExplorer, "还原时停止并重新启动 Windows Explorer（默认关闭）").Key("restart-explorer-restore").Disabled(m.busy.Get)
				ui.Row().Children(func() {
					ui.PrimaryButton("开始还原…").Key("start-restore").Disabled(func() bool { return m.busy.Get() || !m.isAdmin.Get() }).OnClick(m.RequestRestore)
				})
			})
			ui.Column().Style(card).Children(func() {
				ui.Text("还原后").Style(s.FontSize(15), s.FontWeight(s.Semibold))
				ui.Text("1. 检查“当前状态”页签中的路径。\n2. 手动把旧用户文件夹内的文件移动到恢复目录。\n3. 重新登录或重启系统，使所有程序采用恢复后的路径。").Style(s.FontSize(13))
			})
			m.errorBanner()
		})
	})
}

func (m *Model) statusPane() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text("当前注册表路径").Style(s.FontSize(17), s.FontWeight(s.Semibold))
				ui.Text("直接读取当前用户的 User Shell Folders，不受迁移计划影响。").Style(muted)
			})
			ui.Button("刷新状态").Key("refresh-status").Disabled(m.statusLoading.Get).OnClick(m.RefreshStatus)
		})
		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().Style(card).Children(func() {
				ui.For(m.statuses, func(row core.FolderStatus) string { return row.Definition.ID }, func(row core.FolderStatus) {
					ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.Text(row.Definition.Name).Style(s.Width(64), s.NoShrink(true), s.FontWeight(s.Medium))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text(row.Path).Style(s.FontSize(13), s.SingleLine(true)).Tooltip(row.Path)
							ui.Text("注册表值：" + row.SourceName).Style(muted)
						})
						ui.Text(map[bool]string{true: "目录存在", false: "目录缺失"}[row.Exists]).Style(s.Dynamic(func() s.Attr {
							color := s.Palette.Danger
							if row.Exists {
								color = s.Palette.Success
							}
							return s.Of(s.FontSize(12), s.TextColor(color), s.Width(64), s.NoShrink(true))
						}))
					})
				})
				ui.Show(func() bool { return len(m.statuses.Get()) == 0 && !m.statusLoading.Get() }, func() {
					ui.Text("点击“刷新状态”读取当前路径。").Style(muted)
				})
			})
		})
		m.errorBanner()
	})
}

func (m *Model) pathField(label string, value *ui.Signal[string], key, dialogTitle string, browse bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(label).Style(fieldLabel)
		ui.TextInput(value).Label(label).Key(key).Style(pathInput)
		if browse {
			ui.Button("选择…").Key("browse-" + key).Disabled(m.busy.Get).OnClick(func() { m.BrowseFolder(value, dialogTitle) })
		}
	})
}

func (m *Model) errorBanner() {
	ui.Show(func() bool { return m.errorMessage.Get() != "" }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 12), s.Background(s.Palette.Danger.Alpha(0.1)), s.Radius(8)).Children(func() {
			ui.Text(m.errorMessage).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Grow(1)).Key("error-message")
			ui.Button("关闭").Key("dismiss-error").OnClick(func() { m.errorMessage.Set("") })
		})
	})
}

func (m *Model) logPane() {
	ui.Column().Style(s.Width(s.Fill), s.Height(110), s.NoShrink(true), s.Padding(10, 16), s.Gap(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10)).Children(func() {
		ui.Text("运行日志").Style(s.FontSize(13), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Show(func() bool { return m.busy.Get() || m.planLoading.Get() || m.statusLoading.Get() }, func() {
				ui.Spinner().Label("正在处理")
			})
			ui.Text(m.statusMessage).Style(muted, s.Grow(1), s.SingleLine(true)).Key("status-message")
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Text(func() string {
				if len(m.logs.Get()) == 0 {
					return "暂无日志。预检与实际操作的结果会显示在这里。"
				}
				return formatLogs(m.logs.Get())
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Key("log-text")
		})
	})
}

func (m *Model) confirmDialog() {
	ui.Dialog(m.confirmOpen, func(panel ui.Element) {
		panel.Label("确认系统变更").Key("confirm-dialog").Style(s.Width(560), s.Padding(22), s.Gap(12))
		ui.Text(func() string {
			if m.pendingAction.Get() == 1 {
				return "确认迁移用户文件夹？"
			}
			return "确认还原注册表路径？"
		}).Style(s.FontSize(20), s.FontWeight(s.Bold))
		ui.Text(m.confirmText).Style(s.FontSize(13))
		ui.Checkbox(m.confirmAck, "我已阅读并理解上述变更，确认继续").Key("confirm-ack")
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").Key("cancel-operation").OnClick(func() { m.confirmOpen.Set(false) })
			ui.PrimaryButton("确认执行").Key("confirm-operation").Disabled(func() bool { return !m.confirmAck.Get() }).OnClick(m.ConfirmOperation)
		})
	})
}

func (m *Model) aboutDialog() {
	ui.Dialog(m.aboutOpen, func(panel ui.Element) {
		panel.Label("关于 UserDirChanger").Key("about-dialog").Style(s.Width(660), s.Padding(22), s.Gap(12))
		ui.Text("UserDirChanger v"+buildinfo.Version).Style(s.FontSize(20), s.FontWeight(s.Bold))
		ui.Textf("Go + MyGo 原生界面 · %s 构建\n项目许可证：CC BY-NC-SA 4.0", buildinfo.Signature).Style(muted)
		ui.ScrollView().Style(s.Height(360)).Children(func() {
			ui.Text(m.options.LicenseText + "\n\n" + m.options.NoticesText).Style(s.FontSize(11))
		})
		ui.PrimaryButton("关闭").Key("close-about").OnClick(func() { m.aboutOpen.Set(false) })
	})
}
