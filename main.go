package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo"
)

// 窗口与任务栏图标跟随系统深浅色切换；exe 自身的图标由 resources/icon.png 固定为亮色。

//go:embed assets/icon-owl-light.png
var lightWindowIcon []byte

//go:embed assets/icon-owl-dark.png
var darkWindowIcon []byte

func main() {
	// Pre-warm the companion ff.exe worker in parallel with WebView2 startup so
	// session index, pricing catalog, and Magpie caches are hot before first IPC.
	go warmSessionWorker()
	defer stopSessionWorker()

	mygo.Bind(Service{})
	mygo.Theme.SetSource(loadThemeSource())

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "FileFeed",
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  40,
			Width:           1280,
			Height:          820,
			MinWidth:        720,
			MinHeight:       480,
			BackgroundColor: "light-dark(#f4f6f9, #0e1014)",
			URL:             "/",
		})
		applyWindowIcon(win)
		mygo.Theme.OnUpdated(func() {
			for _, open := range mygo.Windows() {
				applyWindowIcon(open)
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// applyWindowIcon 按当前外观选亮色或暗色图标，系统主题变化时由 Theme.OnUpdated 再次调用。
func applyWindowIcon(win *mygo.Window) {
	icon := lightWindowIcon
	if mygo.Theme.IsDark() {
		icon = darkWindowIcon
	}
	_ = win.SetIcon(icon)
}
