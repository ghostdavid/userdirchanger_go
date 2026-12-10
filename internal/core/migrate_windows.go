package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

type mergeEntry struct {
	RelativePath  string
	SourceIsDir   bool
	TargetExisted bool
	TargetIsDir   bool
	ConflictPath  string
	ConflictSaved bool
}

type mergeState struct {
	Item               FolderPlan
	TargetExisted      bool
	DestinationCreated bool
	Entries            []mergeEntry
}

type sourceState struct {
	Source       string
	RollbackPath string
}

type conflictState struct {
	Path         string
	Created      bool
	HasConflicts bool
}

func (s *Service) Migrate(ctx context.Context, options MigrateOptions, emit func(LogEvent)) (result Result, retErr error) {
	if emit == nil {
		emit = func(LogEvent) {}
	}
	plans, err := s.Plan(ctx, options.SourceRoot, options.TargetRoot)
	if err != nil {
		return result, err
	}
	if !s.IsAdministrator() {
		return result, fmt.Errorf("迁移需要管理员权限，请以管理员身份重新启动程序")
	}
	targetRoot, _ := NormalizePath(options.TargetRoot)
	backupPath := strings.TrimSpace(options.BackupPath)
	if backupPath == "" {
		backupPath = filepath.Join(targetRoot, BackupFileName)
	} else if backupPath, err = NormalizePath(backupPath); err != nil {
		return result, fmt.Errorf("备份路径无效：%w", err)
	}
	if err := testTargetDriveWritable(targetRoot); err != nil {
		return result, err
	}
	snapshot, err := s.snapshotRegistry()
	if err != nil {
		return result, fmt.Errorf("无法建立注册表快照：%w", err)
	}
	if err := s.initializeTargetResources(targetRoot, emit); err != nil {
		return result, err
	}
	backupPath, err = availableBackupPath(backupPath)
	if err != nil {
		return result, err
	}
	if err := os.MkdirAll(filepath.Dir(backupPath), 0o755); err != nil {
		return result, fmt.Errorf("无法创建备份目录：%w", err)
	}
	emit(LogEvent{Level: LogInfo, Message: "正在导出完整 User Shell Folders 注册表备份：" + backupPath})
	if err := runNative(ctx, emit, "reg.exe", "export", nativeUserShellFoldersKey, backupPath, "/y"); err != nil {
		return result, fmt.Errorf("注册表备份失败：%w", err)
	}
	if info, err := os.Stat(backupPath); err != nil || info.IsDir() {
		return result, fmt.Errorf("注册表备份文件未生成：%s", backupPath)
	}
	result.BackupPath = backupPath
	emit(LogEvent{Level: LogSuccess, Message: "注册表备份完成：" + backupPath})

	conflict := &conflictState{Path: filepath.Join(targetRoot, ConflictName)}
	conflict.Path, err = availableBackupPath(conflict.Path)
	if err != nil {
		return result, err
	}
	var merges []*mergeState
	var sources []sourceState
	rollbackNeeded := true
	changesStarted := false
	defer func() {
		if retErr == nil || !rollbackNeeded {
			return
		}
		warnings := s.undoMigration(merges, sources, snapshot, conflict, changesStarted)
		details := "完成，未报告其他问题。"
		if len(warnings) > 0 {
			details = strings.Join(warnings, "；")
		}
		retErr = fmt.Errorf("迁移失败，已尝试回滚。原始原因：%v；回滚：%s", retErr, details)
	}()

	if err := s.setRegistryPaths(plans, emit); err != nil {
		return result, err
	}
	changesStarted = true
	if err := os.Mkdir(conflict.Path, 0o755); err != nil {
		return result, fmt.Errorf("无法创建合并冲突备份目录：%w", err)
	}
	conflict.Created = true
	for _, plan := range plans {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		state := &mergeState{Item: plan}
		merges = append(merges, state)
		if err := initializeMergeState(state, conflict, emit); err != nil {
			return result, err
		}
	}
	for _, plan := range plans {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if !plan.SourceExists {
			emit(LogEvent{Level: LogWarning, Message: plan.Definition.Name + "的源目录不存在，已创建目标目录并更新注册表。"})
			continue
		}
		emit(LogEvent{Level: LogInfo, Message: fmt.Sprintf("正在合并%s：%s -> %s", plan.Definition.Name, plan.Source, plan.Destination)})
		err := runNative(ctx, emit, "robocopy.exe", plan.Source, plan.Destination,
			"/E", "/IS", "/COPY:DAT", "/DCOPY:T", "/R:2", "/W:1", "/XJ")
		var exitErr *exec.ExitError
		if err != nil && !errors.As(err, &exitErr) {
			return result, fmt.Errorf("Robocopy 复制失败：%w", err)
		}
		code := 0
		if exitErr != nil {
			code = exitErr.ExitCode()
		}
		if code >= 8 {
			return result, fmt.Errorf("Robocopy 复制失败，退出码 %d。详细日志见运行日志", code)
		}
		emit(LogEvent{Level: LogInfo, Message: fmt.Sprintf("Robocopy 执行完成，退出码 %d。", code)})
	}
	for _, plan := range plans {
		if !plan.SourceExists {
			continue
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		rollbackPath := filepath.Join(filepath.Dir(plan.Source), ".UserDirChanger_"+plan.Definition.TargetName+"_"+randomStamp())
		emit(LogEvent{Level: LogInfo, Message: "正在暂存源目录以便回滚：" + plan.Source})
		if err := os.Rename(plan.Source, rollbackPath); err != nil {
			return result, fmt.Errorf("暂存源目录失败 %s：%w", plan.Source, err)
		}
		sources = append(sources, sourceState{Source: plan.Source, RollbackPath: rollbackPath})
	}
	for _, state := range sources {
		emit(LogEvent{Level: LogInfo, Message: "正在清理源目录回滚副本：" + state.RollbackPath})
		if err := os.RemoveAll(state.RollbackPath); err != nil {
			warning := "迁移已生效，但旧目录清理失败；数据仍保留在：" + state.RollbackPath
			result.Warnings = append(result.Warnings, warning)
			emit(LogEvent{Level: LogWarning, Message: warning})
		}
	}
	if !conflict.HasConflicts && conflict.Created {
		if err := os.RemoveAll(conflict.Path); err != nil {
			result.Warnings = append(result.Warnings, "空合并冲突备份清理失败："+conflict.Path)
		} else {
			conflict.Created = false
		}
	}
	if conflict.HasConflicts {
		result.ConflictPath = conflict.Path
	}
	rollbackNeeded = false
	if err := removeReferenceGodModeFile(targetRoot); err != nil {
		result.Warnings = append(result.Warnings, err.Error())
		emit(LogEvent{Level: LogWarning, Message: err.Error()})
	}
	if options.RestartExplorer {
		if err := restartExplorer(ctx, emit); err != nil {
			result.Warnings = append(result.Warnings, err.Error())
		}
	}
	emit(LogEvent{Level: LogSuccess, Message: "用户文件夹迁移完成。请重新登录或重启系统，确保所有程序采用新路径。"})
	return result, nil
}

func testTargetDriveWritable(targetRoot string) error {
	volume := filepath.VolumeName(targetRoot)
	testDir, err := os.MkdirTemp(volume+`\`, ".userdirchanger-permission-")
	if err != nil {
		return fmt.Errorf("目标磁盘没有读写权限：%w", err)
	}
	if err := os.Remove(testDir); err != nil {
		return fmt.Errorf("权限测试目录清理失败 %s：%w", testDir, err)
	}
	return nil
}

func (s *Service) initializeTargetResources(targetRoot string, emit func(LogEvent)) error {
	emit(LogEvent{Level: LogInfo, Message: "正在创建恢复资源和防删除标记：" + targetRoot})
	if err := os.MkdirAll(targetRoot, 0o755); err != nil {
		return fmt.Errorf("无法创建目标根目录：%w", err)
	}
	for _, marker := range []string{UserDataMarker, BackupMarker} {
		path := filepath.Join(targetRoot, marker)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("创建防删除标记失败 %s：%w", path, err)
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	if s.executablePath == "" {
		return fmt.Errorf("无法定位当前程序，未创建独立还原工具")
	}
	destination := filepath.Join(targetRoot, RestoreToolName)
	if err := copyFile(s.executablePath, destination); err != nil {
		return fmt.Errorf("创建独立还原工具失败：%w", err)
	}
	return nil
}

func availableBackupPath(path string) (string, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return path, nil
	} else if err != nil {
		return "", err
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	stamp := time.Now().Format("20060102_150405")
	for counter := 0; ; counter++ {
		suffix := stamp
		if counter > 0 {
			suffix = fmt.Sprintf("%s_%d", stamp, counter)
		}
		candidate := base + "_" + suffix + ext
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
	}
}

func initializeMergeState(state *mergeState, conflict *conflictState, emit func(LogEvent)) error {
	info, err := os.Lstat(state.Item.Destination)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(state.Item.Destination, 0o755); err != nil {
			return fmt.Errorf("创建目标目录失败：%w", err)
		}
		state.DestinationCreated = true
	} else if err != nil {
		return err
	} else {
		if !info.IsDir() {
			return fmt.Errorf("%s的目标路径不是文件夹：%s", state.Item.Definition.Name, state.Item.Destination)
		}
		state.TargetExisted = true
	}
	if !state.Item.SourceExists {
		return nil
	}
	items, err := getSourceMergeItems(state.Item.Source)
	if err != nil {
		return err
	}
	for _, sourceItem := range items {
		targetPath := filepath.Join(state.Item.Destination, sourceItem.relativePath)
		targetInfo, err := os.Lstat(targetPath)
		targetExists := err == nil
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		entry := &mergeEntry{
			RelativePath: sourceItem.relativePath, SourceIsDir: sourceItem.isDir,
			TargetExisted: targetExists, TargetIsDir: targetExists && targetInfo.IsDir(),
		}
		state.Entries = append(state.Entries, *entry)
		entry = &state.Entries[len(state.Entries)-1]
		if !targetExists || (sourceItem.isDir && entry.TargetIsDir) {
			continue
		}
		entry.ConflictPath = filepath.Join(conflict.Path, state.Item.Definition.TargetName, sourceItem.relativePath)
		if err := os.MkdirAll(filepath.Dir(entry.ConflictPath), 0o755); err != nil {
			return err
		}
		if !sourceItem.isDir && !entry.TargetIsDir {
			err = copyFile(targetPath, entry.ConflictPath)
		} else {
			err = os.Rename(targetPath, entry.ConflictPath)
		}
		if err != nil {
			return fmt.Errorf("保存同名目标项失败 %s：%w", targetPath, err)
		}
		entry.ConflictSaved = true
		conflict.HasConflicts = true
		emit(LogEvent{Level: LogInfo, Message: "同名冲突，原目标项已保存：" + targetPath + " -> " + entry.ConflictPath})
	}
	return nil
}

type sourceMergeItem struct {
	relativePath string
	isDir        bool
}

func getSourceMergeItems(source string) ([]sourceMergeItem, error) {
	var items []sourceMergeItem
	pending := []string{source}
	for len(pending) > 0 {
		directory := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		entries, err := os.ReadDir(directory)
		if err != nil {
			return nil, err
		}
		for _, child := range entries {
			fullPath := filepath.Join(directory, child.Name())
			info, err := os.Lstat(fullPath)
			if err != nil {
				return nil, err
			}
			relative, err := filepath.Rel(source, fullPath)
			if err != nil {
				return nil, err
			}
			items = append(items, sourceMergeItem{relativePath: relative, isDir: info.IsDir()})
			if info.IsDir() && !isReparsePoint(info) {
				pending = append(pending, fullPath)
			}
		}
	}
	return items, nil
}

func isReparsePoint(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func (s *Service) undoMigration(merges []*mergeState, sources []sourceState, snapshot []registryValue, conflict *conflictState, restoreTargets bool) []string {
	var warnings []string
	for i := len(sources) - 1; i >= 0; i-- {
		state := sources[i]
		if _, err := os.Lstat(state.RollbackPath); err == nil {
			if _, err := os.Lstat(state.Source); errors.Is(err, os.ErrNotExist) {
				if err := os.Rename(state.RollbackPath, state.Source); err != nil {
					warnings = append(warnings, "恢复源目录失败："+state.Source+"；保留位置："+state.RollbackPath)
				}
			}
		}
	}
	if restoreTargets {
		targetWarnings := undoMergeCopies(merges)
		warnings = append(warnings, targetWarnings...)
		if conflict.Created {
			if len(targetWarnings) == 0 {
				if err := os.RemoveAll(conflict.Path); err != nil {
					warnings = append(warnings, "清理合并冲突备份失败："+conflict.Path)
				} else {
					conflict.Created = false
				}
			} else {
				warnings = append(warnings, "目标目录未完全恢复，合并冲突备份保留在："+conflict.Path)
			}
		}
	}
	if err := s.restoreRegistrySnapshot(snapshot); err != nil {
		warnings = append(warnings, "恢复注册表失败："+err.Error())
	}
	return warnings
}

func undoMergeCopies(states []*mergeState) []string {
	var warnings []string
	for i := len(states) - 1; i >= 0; i-- {
		state := states[i]
		if state.DestinationCreated {
			if err := os.RemoveAll(state.Item.Destination); err != nil {
				warnings = append(warnings, "清理新建目标目录失败："+state.Item.Destination+"；"+err.Error())
			}
			continue
		}
		if !state.TargetExisted {
			continue
		}
		entries := append([]mergeEntry(nil), state.Entries...)
		sort.Slice(entries, func(i, j int) bool { return len(entries[i].RelativePath) > len(entries[j].RelativePath) })
		for _, entry := range entries {
			targetPath := filepath.Join(state.Item.Destination, entry.RelativePath)
			if entry.TargetExisted && !entry.ConflictSaved {
				continue
			}
			if entry.TargetExisted {
				if _, err := os.Lstat(entry.ConflictPath); err != nil {
					warnings = append(warnings, "找不到冲突备份："+entry.ConflictPath)
					continue
				}
				if _, err := os.Lstat(targetPath); err == nil {
					if err := os.RemoveAll(targetPath); err != nil {
						warnings = append(warnings, "恢复目标项失败："+targetPath+"；"+err.Error())
						continue
					}
				}
				if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
					warnings = append(warnings, err.Error())
					continue
				}
				if err := os.Rename(entry.ConflictPath, targetPath); err != nil {
					warnings = append(warnings, "恢复目标项失败："+targetPath+"；"+err.Error())
				}
			} else if _, err := os.Lstat(targetPath); err == nil {
				if err := os.RemoveAll(targetPath); err != nil {
					warnings = append(warnings, "移除本次新增项失败："+targetPath+"；"+err.Error())
				}
			}
		}
	}
	return warnings
}

func copyFile(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("不是普通文件：%s", source)
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Chtimes(destination, info.ModTime(), info.ModTime())
}

func randomStamp() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

func removeReferenceGodModeFile(targetRoot string) error {
	path := filepath.Join(filepath.VolumeName(targetRoot)+`\`, "上帝模式.{ED7BA470-8E54-465E-825C-99712043E01C}")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return nil
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("参考标记清理失败：%w", err)
	}
	return nil
}
