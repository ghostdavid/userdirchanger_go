package main

import (
	_ "embed"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"userdirchanger_go/internal/core"
	"userdirchanger_go/internal/uiapp"
)

//go:embed LICENSE
var licenseText string

//go:embed THIRD_PARTY_NOTICES.md
var noticesText string

//go:embed resources/icon.png
var iconPNG []byte

//go:embed resources/icon.svg
var iconSVG []byte

func main() {
	var backend core.Backend = core.NewService()
	if automationBuild && os.Getenv("USERDIRCHANGER_UI_TEST") == "1" {
		backend = newUITestBackend()
	}
	restoreMode := strings.EqualFold(filepath.Base(os.Args[0]), core.RestoreToolName)
	titleIcon, err := ui.ParseSVG(iconSVG)
	if err != nil {
		log.Printf("解码标题栏图标失败: %v", err)
	}
	model := uiapp.NewModel(backend, uiapp.Options{
		RestoreMode: restoreMode, LicenseText: licenseText, NoticesText: noticesText, TitleIcon: titleIcon,
	})
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title: "UserDirChanger", Width: 1180, Height: 960,
			MinWidth: 900, MinHeight: 960,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 44,
			Content: ui.View(model.View),
		})
		if err := window.SetIcon(iconPNG); err != nil {
			log.Printf("设置窗口图标失败: %v", err)
		}
		model.SetWindow(window)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
