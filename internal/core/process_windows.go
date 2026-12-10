package core

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/sys/windows"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const createNoWindow = 0x08000000

func hiddenCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

func runNative(ctx context.Context, emit func(LogEvent), name string, args ...string) error {
	cmd := hiddenCommand(ctx, name, args...)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 %s：%w", name, err)
	}
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		if emit != nil {
			emit(LogEvent{Level: LogInfo, Message: nativeOutputText(scanner.Bytes())})
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if scanErr != nil {
		return fmt.Errorf("读取 %s 输出失败：%w", name, scanErr)
	}
	return waitErr
}

func nativeOutputText(data []byte) string {
	data = bytes.TrimRight(data, "\r")
	if utf8.Valid(data) {
		return string(data)
	}
	if len(data) >= 2 && len(data)%2 == 0 && bytes.IndexByte(data, 0) >= 0 {
		words := make([]uint16, len(data)/2)
		for i := range words {
			words[i] = uint16(data[2*i]) | uint16(data[2*i+1])<<8
		}
		if len(words) > 0 && (words[0] == 0xFEFF || words[0] == 0xFFFE) {
			words = words[1:]
		}
		return string(utf16.Decode(words))
	}
	cp, _ := windows.GetConsoleOutputCP()
	if cp == 936 || cp == 0 {
		if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data); err == nil {
			return string(decoded)
		}
	}
	return strings.ToValidUTF8(string(data), "�")
}
