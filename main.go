package main

import (
	"embed"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"gal-launcher-v2/internal/app"
	"gal-launcher-v2/internal/updater"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

var appVersion = "2.0.1"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("gal-launcher-v2", appVersion)
		return
	}

	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "--wait-pid=") {
			if pid, err := strconv.Atoi(strings.TrimPrefix(arg, "--wait-pid=")); err == nil && pid > 0 {
				updater.WaitForProcessExit(pid, 8*time.Second)
			}
		}
	}
	updater.CleanupOldExecutable()

	container, err := app.NewContainer(app.Config{
		Version: appVersion,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize gal-launcher-v2: %v\n", err)
		showStartupError("Gal Launcher 无法启动", err.Error())
		os.Exit(1)
	}

	err = wails.Run(&options.App{
		Title:     "Gal Launcher",
		Width:     1360,
		Height:    840,
		MinWidth:  760,
		MinHeight: 560,
		AssetServer: &assetserver.Options{
			Assets: assets,
			Middleware: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					container.ServeMediaHTTP(w, r, next)
				})
			},
		},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.SystemDefault,
			Messages:             webViewMessages(),
		},
		OnStartup:     container.Startup,
		OnDomReady:    container.DomReady,
		OnBeforeClose: container.BeforeClose,
		OnShutdown:    container.Shutdown,
		Bind:          container.Services(),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "wails host exited with error: %v\n", err)
		hint := "请完全退出启动器后重新打开。如仍失败，请在反馈时附上下面的原始错误；不需要删除游戏库或重新导入。"
		if strings.Contains(strings.ToLower(err.Error()), "webview2") {
			hint += "\n\n" + webViewOfflineHelp
		}
		showStartupError("Gal Launcher 无法打开主窗口", hint+"\n\n原始错误："+err.Error())
		os.Exit(1)
	}
}

const webViewOfflineHelp = "离线电脑：在能联网的电脑打开微软官网 https://developer.microsoft.com/microsoft-edge/webview2/ ，在 Download the WebView2 Runtime 中选 Evergreen Standalone Installer，下载与目标 Windows 系统架构匹配的安装包，复制到目标电脑安装，再打开启动器。Bootstrapper 是联网引导程序，不是离线安装包。"

func webViewMessages() *windows.Messages {
	return &windows.Messages{
		InstallationRequired: "Gal Launcher 需要 Microsoft Edge WebView2 Runtime 显示界面。点确定联网安装，或取消后手动安装。\n\n" + webViewOfflineHelp,
		UpdateRequired:       "本机 WebView2 Runtime 版本过低。点确定联网更新，或取消后手动安装新版。\n\n" + webViewOfflineHelp,
		MissingRequirements:  "Gal Launcher 缺少界面运行环境",
		Webview2NotInstalled: "未安装所需版本的 WebView2 Runtime。",
		Error:                "Gal Launcher 界面错误",
		FailedToInstall:      "WebView2 Runtime 安装未完成。\n\n" + webViewOfflineHelp,
		DownloadPage:         "点确定打开微软 WebView2 下载页。\n\n" + webViewOfflineHelp + "\n\n所需最低版本：",
		PressOKToInstall:     "",
		ContactAdmin:         "此电脑需要 WebView2 Runtime。若系统限制安装，请让设备管理员安装。\n\n" + webViewOfflineHelp,
		InvalidFixedWebview2: "指定的 WebView2 目录无效或版本过低，请检查运行时路径和版本。",
		WebView2ProcessCrash: "WebView2 界面进程已退出，请重新打开 Gal Launcher。若多次发生，请更新 WebView2 Runtime。",
	}
}
