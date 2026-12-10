package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func (s *Service) Restore(ctx context.Context, options RestoreOptions, emit func(LogEvent)) (Result, error) {
	var result Result
	if emit == nil {
		emit = func(LogEvent) {}
	}
	if !s.IsAdministrator() {
		return result, fmt.Errorf("还原需要管理员权限，请以管理员身份重新启动程序")
	}
	backupPath, err := NormalizePath(options.BackupPath)
	if err != nil {
		return result, fmt.Errorf("备份路径无效：%w", err)
	}
	info, err := os.Stat(backupPath)
	if err != nil || info.IsDir() {
		return result, fmt.Errorf("找不到注册表备份文件：%s", backupPath)
	}
	profileRoot, err := NormalizePath(options.ProfileRoot)
	if err != nil {
		return result, fmt.Errorf("恢复位置无效：%w", err)
	}
	result.BackupPath = backupPath
	explorerStopped := false
	defer func() {
		if explorerStopped {
			_ = startExplorer()
		}
	}()
	if options.RestartExplorer {
		emit(LogEvent{Level: LogInfo, Message: "正在停止 Windows Explorer。"})
		stopExplorer(ctx, emit)
		explorerStopped = true
	}
	for _, definition := range Definitions {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		path := filepath.Join(profileRoot, definition.TargetName)
		if err := os.MkdirAll(path, 0o755); err != nil {
			return result, fmt.Errorf("创建恢复目录失败 %s：%w", path, err)
		}
		emit(LogEvent{Level: LogInfo, Message: definition.Name + "：" + path})
	}
	if info, err := os.Stat(filepath.Join(profileRoot, "Desktop")); err != nil || !info.IsDir() {
		return result, fmt.Errorf("恢复目录创建失败")
	}
	emit(LogEvent{Level: LogInfo, Message: "正在导入注册表备份：" + backupPath})
	if err := runNative(ctx, emit, "regedit.exe", "/S", backupPath); err != nil {
		return result, fmt.Errorf("注册表还原失败：%w", err)
	}
	if options.RestartExplorer {
		time.Sleep(time.Second)
		if err := startExplorer(); err != nil {
			return result, fmt.Errorf("启动 Windows Explorer 失败：%w", err)
		}
		explorerStopped = false
	}
	if options.RestoreTool {
		if err := s.removeRestoreToolCopy(); err != nil {
			result.Warnings = append(result.Warnings, "独立还原工具自删除启动失败："+err.Error())
		}
	}
	emit(LogEvent{Level: LogSuccess, Message: "注册表还原完成。文件不会自动搬回，请手动移动旧用户文件夹内的文件；如未生效请重启系统。"})
	return result, nil
}

func stopExplorer(ctx context.Context, emit func(LogEvent)) {
	if err := runNative(ctx, emit, "taskkill.exe", "/IM", "explorer.exe", "/F"); err != nil {
		emit(LogEvent{Level: LogWarning, Message: "停止 Explorer 时系统返回：" + err.Error()})
	}
}

func startExplorer() error {
	windowsDir := os.Getenv("WINDIR")
	if windowsDir == "" {
		windowsDir = `C:\Windows`
	}
	cmd := exec.Command(filepath.Join(windowsDir, "explorer.exe"))
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func restartExplorer(ctx context.Context, emit func(LogEvent)) error {
	emit(LogEvent{Level: LogInfo, Message: "正在重启 Windows Explorer。"})
	stopExplorer(ctx, emit)
	time.Sleep(time.Second)
	if err := startExplorer(); err != nil {
		return fmt.Errorf("Windows Explorer 启动失败：%w", err)
	}
	return nil
}

func (s *Service) removeRestoreToolCopy() error {
	if s.executablePath == "" {
		return fmt.Errorf("无法定位当前程序")
	}
	command := `ping 127.0.0.1 -n 3 >nul & del /q "` + s.executablePath + `"`
	cmd := exec.Command(os.Getenv("ComSpec"), "/c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
