package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kirin233x/kkbots/internal/voice"
)

// 界面接口里和语音有关的几个口子。引擎留空：这里只用得到语音助手。
func TestVoiceStatus(t *testing.T) {
	// 没有助手（网页版）：说不带，不算出错。
	if out, err := (&UI{}).call("voice", request{}); err != nil || out != (voice.Status{}) {
		t.Fatal(out, err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("用 sh 装成助手")
	}
	bin := filepath.Join(t.TempDir(), "listen")
	body := `{"ok":true,"available":false,"local":false,"speech":1,"microphone":0,"mic":"内置麦克风"}`
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '"+body+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ui := &UI{Voice: &voice.Listener{Bin: bin}}
	// 助手说的照原样转给界面：麦克风叫什么、授没授权、能不能只在本机识别。
	out, err := ui.call("voice", request{})
	if want := (voice.Status{Helper: true, Mic: "内置麦克风", Speech: 1}); err != nil || out != want {
		t.Fatal(out, err)
	}
}

func TestVoiceOverHTTP(t *testing.T) {
	post := func(method string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/"+method, strings.NewReader("{}"))
		req.Header.Set("content-type", "application/json")
		(&UI{}).ServeHTTP(r, req)
		return r
	}
	if r := post("voice"); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"helper":false`) {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := post("hush"); r.Code != http.StatusOK {
		t.Fatal(r.Code, r.Body.String())
	}
	// 网页版没有助手，叫它听就说听不了，不能不吭声、也不能崩。
	if r := post("listen"); !strings.Contains(r.Body.String(), "不能语音输入") {
		t.Fatal(r.Code, r.Body.String())
	}
}
