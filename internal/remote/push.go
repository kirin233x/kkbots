package remote

// iPhone 锁屏后收不到长连接，改由电脑发给苹果，苹果送过去。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kirin233x/kkbots/internal/apns"
	"github.com/kirin233x/kkbots/internal/link"
)

// push 是推送的设置。密钥单独放在 apns.pem，不写进这里。
type push struct {
	Key   string `json:"key,omitempty"`  // 密钥编号
	Team  string `json:"team,omitempty"` // 团队编号
	Brief bool   `json:"brief,omitempty"`
}

// Push 是设置里要显示的。
type Push struct {
	On      bool   `json:"on"`
	Key     string `json:"key"`
	Team    string `json:"team"`
	Brief   bool   `json:"brief"`   // 通知里不写内容
	Ready   int    `json:"ready"`   // 有几台 iPhone 登记过
	Problem string `json:"problem"` // 上次没发出去的原因
}

func (h *Host) pushStatus() Push {
	p := Push{On: h.apns != nil, Key: h.file.Push.Key, Team: h.file.Push.Team, Brief: h.file.Push.Brief, Problem: h.problem}
	for _, x := range h.file.Phones {
		if x.Token != "" {
			p.Ready++
		}
	}
	return p
}

// loadPush 读出密钥。坏了不影响别的，设置里会说。
func (h *Host) loadPush() {
	if h.file.Push.Key == "" {
		return
	}
	b, err := os.ReadFile(h.path("apns.pem"))
	if err == nil {
		h.apns, err = apns.New(apns.Key{PEM: string(b), ID: h.file.Push.Key, Team: h.file.Push.Team}, h.opt.Apple...)
	}
	if err != nil {
		h.problem = "推送密钥读不出来，重新选一次"
	}
}

// SavePush 存下密钥。text 空着表示密钥不变，只改别的。
func (h *Host) SavePush(text, key, team string, brief bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	key, team = strings.ToUpper(strings.TrimSpace(key)), strings.ToUpper(strings.TrimSpace(team))
	if text == "" {
		b, err := os.ReadFile(h.path("apns.pem"))
		if err != nil {
			return errors.New("先选下载下来的 .p8 文件")
		}
		text = string(b)
	}
	c, err := apns.New(apns.Key{PEM: text, ID: key, Team: team}, h.opt.Apple...)
	if err != nil {
		return err
	}
	if err := os.WriteFile(h.path("apns.pem"), []byte(text), 0o600); err != nil {
		return err
	}
	h.apns, h.problem, h.file.Push = c, "", push{Key: key, Team: team, Brief: brief}
	return h.save()
}

// DropPush 删掉密钥，不再推送。
func (h *Host) DropPush() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.Remove(h.path("apns.pem")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	h.apns, h.problem, h.file.Push = nil, "", push{}
	return h.save()
}

// TestPush 给每台登记过的 iPhone 发一条试试。
func (h *Host) TestPush() error {
	h.mu.Lock()
	on, ready := h.apns != nil, h.pushStatus().Ready
	h.mu.Unlock()
	if !on {
		return errors.New("先填好密钥")
	}
	if ready == 0 {
		return errors.New("还没有 iPhone 登记。在手机上打开一次应用，允许通知；应用要带推送权限重新装，见下面的说明")
	}
	return h.send(link.Note{ID: time.Now().UnixMicro(), Kind: "decide", Title: "kkbots", Body: "锁屏也能收到了。"})
}

var hexToken = regexp.MustCompile(`^[0-9a-f]{32,400}$`)
var bundle = regexp.MustCompile(`^[A-Za-z0-9.-]{3,155}$`)

// register 记下手机报来的编号，告诉它这边会不会推。
func (h *Host) register(w http.ResponseWriter, r *http.Request, print string) {
	var in struct{ Token, Topic string }
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil || in.Token != "" && (!hexToken.MatchString(in.Token) || !bundle.MatchString(in.Topic)) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(h.file.Phones, func(p Phone) bool { return p.Print == print })
	if i < 0 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if p := &h.file.Phones[i]; p.Token != in.Token || p.Topic != in.Topic {
		p.Token, p.Topic, p.Apple = in.Token, in.Topic, ""
		_ = h.save()
	}
	reply(w, http.StatusOK, map[string]any{"ok": true})
}

// send 把一条推给每台登记过的 iPhone，返回第一个没发出去的原因。
func (h *Host) send(n link.Note) error {
	h.mu.Lock()
	c, brief, phones := h.apns, h.file.Push.Brief, slices.Clone(h.file.Phones)
	h.mu.Unlock()
	if c == nil {
		return nil
	}
	x := apns.Note{ID: strconv.FormatInt(n.ID, 10), Title: n.Title, Body: n.Body, Thread: n.ChatID, Loud: n.Kind != "done"}
	if brief {
		x.Title, x.Body = "kkbots", map[bool]string{true: "有事找你", false: "有件事做完了"}[x.Loud]
	}
	var first error
	for _, p := range phones {
		if p.Token == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		host, err := c.Send(ctx, apns.To{Token: p.Token, Topic: p.Topic, Host: p.Apple}, x)
		cancel()
		h.mu.Lock()
		if i := slices.IndexFunc(h.file.Phones, func(q Phone) bool { return q.ID == p.ID && q.Token == p.Token }); i >= 0 {
			q := &h.file.Phones[i]
			switch {
			case errors.Is(err, apns.ErrGone):
				q.Token = ""
				_ = h.save()
			case err == nil && q.Apple != host:
				q.Apple = host
				_ = h.save()
			}
		}
		h.problem = ""
		if err != nil {
			h.problem = err.Error()
			if first == nil {
				first = err
			}
		}
		h.mu.Unlock()
	}
	return first
}
