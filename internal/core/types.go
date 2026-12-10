package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	BackupFileName  = "UserDirChanger_Backups.reg"
	RestoreToolName = "UserDirChanger还原工具.exe"
	ConflictName    = "UserDirChanger_合并冲突备份"
	UserDataMarker  = "本目录为用户数据文件,请勿删除"
	BackupMarker    = "UserDirChanger_Backups为还原备份文件，请勿删除"
)

type Definition struct {
	ID         string
	Name       string
	TargetName string
	ValueNames []string
}

var Definitions = []Definition{
	{ID: "desktop", Name: "桌面", TargetName: "Desktop", ValueNames: []string{"Desktop"}},
	{ID: "documents", Name: "文档", TargetName: "Documents", ValueNames: []string{"Personal", "{F42EE2D3-909F-4907-8871-4C22FC0BF756}"}},
	{ID: "downloads", Name: "下载", TargetName: "Downloads", ValueNames: []string{"{374DE290-123F-4565-9164-39C4925E467B}", "{7D83EE9B-2244-4E70-B1F5-5393042AF1E4}"}},
	{ID: "music", Name: "音乐", TargetName: "Music", ValueNames: []string{"My Music", "{A0C69A99-21C8-4671-8703-7934162FCF1D}"}},
	{ID: "pictures", Name: "图片", TargetName: "Pictures", ValueNames: []string{"My Pictures", "{0DDD015D-B06C-45D5-8C4C-F59713854639}"}},
	{ID: "videos", Name: "视频", TargetName: "Videos", ValueNames: []string{"My Video", "{35286A68-3C57-41A1-BBB1-0EAE73D76C95}"}},
}

type FolderPlan struct {
	Definition    Definition
	Source        string
	Destination   string
	SourceExists  bool
	TargetExisted bool
}

type FolderStatus struct {
	Definition Definition
	Path       string
	Exists     bool
	SourceName string
}

type MigrateOptions struct {
	SourceRoot      string
	TargetRoot      string
	BackupPath      string
	RestartExplorer bool
}

type RestoreOptions struct {
	BackupPath      string
	ProfileRoot     string
	RestartExplorer bool
	RestoreTool     bool
}

type Result struct {
	BackupPath   string
	ConflictPath string
	Warnings     []string
}

type LogLevel string

const (
	LogInfo    LogLevel = "info"
	LogWarning LogLevel = "warning"
	LogError   LogLevel = "error"
	LogSuccess LogLevel = "success"
)

type LogEvent struct {
	Time    time.Time
	Level   LogLevel
	Message string
}

type Backend interface {
	DefaultProfileRoot() string
	IsAdministrator() bool
	Plan(context.Context, string, string) ([]FolderPlan, error)
	Status(context.Context) ([]FolderStatus, error)
	Migrate(context.Context, MigrateOptions, func(LogEvent)) (Result, error)
	Restore(context.Context, RestoreOptions, func(LogEvent)) (Result, error)
}

func DefaultProfileRoot() string {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	name := os.Getenv("USERNAME")
	if name == "" {
		name = os.Getenv("USER")
	}
	return filepath.Join(drive+`\`, "Users", name)
}

func NormalizePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("路径不能为空")
	}
	path = os.ExpandEnv(path)
	full, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("无法解析路径 %q：%w", path, err)
	}
	return filepath.Clean(full), nil
}

func PathsOverlap(first, second string) bool {
	a, errA := NormalizePath(first)
	b, errB := NormalizePath(second)
	if errA != nil || errB != nil {
		return true
	}
	a = strings.TrimRight(a, `\/`)
	b = strings.TrimRight(b, `\/`)
	return strings.EqualFold(a, b) ||
		hasPathPrefix(a, b) || hasPathPrefix(b, a)
}

func hasPathPrefix(path, parent string) bool {
	prefix := strings.TrimRight(parent, `\/`) + `\`
	return len(path) > len(prefix) && strings.EqualFold(path[:len(prefix)], prefix)
}
