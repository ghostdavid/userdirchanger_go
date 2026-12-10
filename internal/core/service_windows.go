package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const userShellFoldersKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`

const nativeUserShellFoldersKey = `HKEY_CURRENT_USER\` + userShellFoldersKey

var procRegSetValueExW = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegSetValueExW")

type Service struct {
	executablePath string
}

type registryValue struct {
	Name   string
	Exists bool
	Type   uint32
	Data   []byte
}

func NewService() *Service {
	exe, _ := os.Executable()
	return &Service{executablePath: exe}
}

func (s *Service) DefaultProfileRoot() string { return DefaultProfileRoot() }

func (s *Service) IsAdministrator() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func (s *Service) Plan(ctx context.Context, sourceRoot, targetRoot string) ([]FolderPlan, error) {
	sourceRoot, err := NormalizePath(sourceRoot)
	if err != nil {
		return nil, fmt.Errorf("源用户目录无效：%w", err)
	}
	targetRoot, err = NormalizePath(targetRoot)
	if err != nil {
		return nil, fmt.Errorf("目标根目录无效：%w", err)
	}
	volume := filepath.VolumeName(targetRoot)
	if volume == "" {
		return nil, fmt.Errorf("目标位置必须位于本地固定磁盘")
	}
	driveRoot := volume + `\`
	if strings.EqualFold(targetRoot, driveRoot) {
		return nil, fmt.Errorf("目标位置不能是磁盘根目录，请指定类似 D:\\UserData 的子目录")
	}
	rootUTF16, err := windows.UTF16PtrFromString(driveRoot)
	if err != nil {
		return nil, err
	}
	if windows.GetDriveType(rootUTF16) != windows.DRIVE_FIXED {
		return nil, fmt.Errorf("目标磁盘不存在、未就绪或不是固定磁盘：%s", driveRoot)
	}
	plans := make([]FolderPlan, 0, len(Definitions))
	for _, definition := range Definitions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source := filepath.Join(sourceRoot, definition.TargetName)
		destination := filepath.Join(targetRoot, definition.TargetName)
		if PathsOverlap(source, destination) {
			return nil, fmt.Errorf("%s的源目录与目标目录重叠：%s -> %s", definition.Name, source, destination)
		}
		sourceExists, err := requireDirectory(source, "源")
		if err != nil {
			return nil, fmt.Errorf("%s：%w", definition.Name, err)
		}
		targetExists, err := requireDirectory(destination, "目标")
		if err != nil {
			return nil, fmt.Errorf("%s：%w", definition.Name, err)
		}
		plans = append(plans, FolderPlan{
			Definition: definition, Source: source, Destination: destination,
			SourceExists: sourceExists, TargetExisted: targetExists,
		})
	}
	return plans, nil
}

func requireDirectory(path, label string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("无法检查%s目录 %s：%w", label, path, err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s路径不是文件夹：%s", label, path)
	}
	return true, nil
}

func (s *Service) Status(ctx context.Context) ([]FolderStatus, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, userShellFoldersKey, registry.QUERY_VALUE)
	if err != nil {
		return nil, fmt.Errorf("无法打开当前用户的 User Shell Folders：%w", err)
	}
	defer key.Close()
	rows := make([]FolderStatus, 0, len(Definitions))
	for _, definition := range Definitions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := FolderStatus{Definition: definition}
		for _, name := range definition.ValueNames {
			value, _, err := key.GetStringValue(name)
			if errors.Is(err, registry.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("读取注册表值 %s 失败：%w", name, err)
			}
			if strings.TrimSpace(value) == "" {
				continue
			}
			expanded, err := registry.ExpandString(value)
			if err != nil {
				return nil, fmt.Errorf("展开注册表路径 %s 失败：%w", name, err)
			}
			row.Path, err = NormalizePath(expanded)
			if err != nil {
				return nil, err
			}
			row.SourceName = name
			break
		}
		if row.Path == "" {
			row.Path = filepath.Join(DefaultProfileRoot(), definition.TargetName)
			row.SourceName = "默认路径"
		}
		info, err := os.Stat(row.Path)
		row.Exists = err == nil && info.IsDir()
		rows = append(rows, row)
	}
	return rows, nil
}

func (s *Service) snapshotRegistry() ([]registryValue, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, userShellFoldersKey, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer key.Close()
	var snapshot []registryValue
	for _, definition := range Definitions {
		for _, name := range definition.ValueNames {
			n, typ, err := key.GetValue(name, nil)
			if errors.Is(err, registry.ErrNotExist) {
				snapshot = append(snapshot, registryValue{Name: name})
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("读取注册表快照 %s 失败：%w", name, err)
			}
			data := make([]byte, n)
			if n > 0 {
				_, _, err = key.GetValue(name, data)
				if err != nil {
					return nil, fmt.Errorf("读取注册表快照 %s 失败：%w", name, err)
				}
			}
			snapshot = append(snapshot, registryValue{Name: name, Exists: true, Type: typ, Data: data})
		}
	}
	return snapshot, nil
}

func (s *Service) setRegistryPaths(plans []FolderPlan, emit func(LogEvent)) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, userShellFoldersKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("无法以可写方式打开 User Shell Folders：%w", err)
	}
	defer key.Close()
	for _, plan := range plans {
		emit(LogEvent{Level: LogInfo, Message: fmt.Sprintf("注册表路径：%s -> %s", plan.Definition.Name, plan.Destination)})
		for _, name := range plan.Definition.ValueNames {
			if err := key.SetExpandStringValue(name, plan.Destination); err != nil {
				return fmt.Errorf("写入注册表值失败：%s\\%s：%w", nativeUserShellFoldersKey, name, err)
			}
		}
	}
	return nil
}

func (s *Service) restoreRegistrySnapshot(snapshot []registryValue) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, userShellFoldersKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	for _, value := range snapshot {
		if !value.Exists {
			if err := key.DeleteValue(value.Name); err != nil && !errors.Is(err, registry.ErrNotExist) {
				return fmt.Errorf("删除注册表值 %s 失败：%w", value.Name, err)
			}
			continue
		}
		name, err := syscall.UTF16PtrFromString(value.Name)
		if err != nil {
			return err
		}
		var data *byte
		if len(value.Data) > 0 {
			data = &value.Data[0]
		}
		result, _, _ := procRegSetValueExW.Call(
			uintptr(syscall.Handle(key)), uintptr(unsafe.Pointer(name)), 0,
			uintptr(value.Type), uintptr(unsafe.Pointer(data)), uintptr(len(value.Data)),
		)
		if result != 0 {
			return fmt.Errorf("恢复注册表值 %s 失败：%w", value.Name, syscall.Errno(result))
		}
	}
	return nil
}
