//go:build darwin || windows || gui

package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// reveal 打开文件夹。
func reveal(path string) error {
	switch runtime.GOOS {
	case "darwin":
		return start("open", path)
	case "windows":
		return start("explorer", path)
	}
	return start("xdg-open", path)
}

// 只有看一眼不会执行什么的类型才直接打开。脚本、程序这些只在文件夹里指出来，防止点一下就跑起来。
var viewable = strings.Fields(".html .htm .svg .png .jpg .jpeg .gif .webp .bmp .heic .pdf .txt .md .csv .json .docx .xlsx .pptx .pages .numbers .key .mp4 .mov .mp3 .wav .m4a")

func openFile(path string) error {
	if slices.Contains(viewable, strings.ToLower(filepath.Ext(path))) {
		return reveal(path)
	}
	switch runtime.GOOS {
	case "darwin":
		return start("open", "-R", path)
	case "windows":
		return start("explorer", "/select,", path)
	}
	return reveal(filepath.Dir(path))
}
