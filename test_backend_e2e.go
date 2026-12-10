//go:build e2e

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"userdirchanger_go/internal/core"
)

type uiTestBackend struct{}

func newUITestBackend() core.Backend { return uiTestBackend{} }

func (uiTestBackend) DefaultProfileRoot() string { return `C:\Users\Demo` }
func (uiTestBackend) IsAdministrator() bool      { return true }

func (uiTestBackend) Plan(_ context.Context, source, target string) ([]core.FolderPlan, error) {
	if strings.TrimSpace(source) == "" || strings.TrimSpace(target) == "" {
		return nil, fmt.Errorf("源用户目录和目标根目录均不能为空")
	}
	if strings.Contains(target, "invalid") {
		return nil, fmt.Errorf("隔离测试预检：目标路径无效")
	}
	plans := make([]core.FolderPlan, 0, len(core.Definitions))
	for _, definition := range core.Definitions {
		sourcePath := filepath.Join(source, definition.TargetName)
		targetPath := filepath.Join(target, definition.TargetName)
		if core.PathsOverlap(sourcePath, targetPath) {
			return nil, fmt.Errorf("%s的源目录与目标目录重叠", definition.Name)
		}
		plans = append(plans, core.FolderPlan{
			Definition: definition, Source: sourcePath, Destination: targetPath,
			SourceExists: true, TargetExisted: definition.ID == "documents" || definition.ID == "downloads",
		})
	}
	return plans, nil
}

func (uiTestBackend) Status(context.Context) ([]core.FolderStatus, error) {
	rows := make([]core.FolderStatus, 0, len(core.Definitions))
	for _, definition := range core.Definitions {
		rows = append(rows, core.FolderStatus{
			Definition: definition, Path: filepath.Join(`D:\UserData`, definition.TargetName),
			Exists: true, SourceName: definition.ValueNames[0],
		})
	}
	return rows, nil
}

func (uiTestBackend) Migrate(_ context.Context, options core.MigrateOptions, emit func(core.LogEvent)) (core.Result, error) {
	emit(core.LogEvent{Level: core.LogInfo, Message: "隔离测试：未修改注册表或文件系统"})
	emit(core.LogEvent{Level: core.LogSuccess, Message: "隔离测试迁移流程完成"})
	return core.Result{BackupPath: filepath.Join(options.TargetRoot, core.BackupFileName)}, nil
}

func (uiTestBackend) Restore(_ context.Context, options core.RestoreOptions, emit func(core.LogEvent)) (core.Result, error) {
	emit(core.LogEvent{Level: core.LogInfo, Message: "隔离测试：未导入注册表或创建目录"})
	emit(core.LogEvent{Level: core.LogSuccess, Message: "隔离测试还原流程完成"})
	return core.Result{BackupPath: options.BackupPath}, nil
}
