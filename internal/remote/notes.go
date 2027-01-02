package remote

// 要告诉手机的事。手机断线时攒着，连上后补。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/kirin233x/kkbots/internal/core"
	"github.com/kirin233x/kkbots/internal/link"
)

const (
	notesMax = 50
	notesFor = 12 * time.Hour
)

type notes struct {
	mu   sync.Mutex
	list []link.Note
	at   int64
	wake chan struct{}
	seen time.Time // 用户上次动这台电脑
}

// 编号从现在的时间开始，应用重启后也只增不减。
func (n *notes) start() { n.at, n.wake = time.Now().UnixMicro(), make(chan struct{}) }

func (n *notes) add(x core.Notification) (link.Note, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	// 人就坐在电脑前，做完了他看得见。要他决定、出错了的还是说，他可能刚走开。
	if x.Kind == "done" && time.Since(n.seen) < time.Minute {
		return link.Note{}, false
	}
	n.at = max(n.at+1, time.Now().UnixMicro())
	out := link.Note{ID: n.at, Kind: x.Kind, Title: x.Title, Body: x.Body, ChatID: x.ChatID, At: time.Now()}
	n.list = append(n.list, out)
	if len(n.list) > notesMax {
		n.list = n.list[len(n.list)-notesMax:]
	}
	close(n.wake)
	n.wake = make(chan struct{})
	return out, true
}

func (n *notes) here() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.seen = time.Now()
}

func (n *notes) last() int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.at
}

func (n *notes) after(id int64) ([]link.Note, chan struct{}) {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []link.Note
	for _, x := range n.list {
		if x.ID > id && time.Since(x.At) < notesFor {
			out = append(out, x)
		}
	}
	return out, n.wake
}

func (n *notes) serve(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	w.Header().Set("content-type", "text/event-stream")
	c := http.NewResponseController(w)
	fmt.Fprint(w, ": hi\n\n")
	_ = c.Flush()
	for {
		list, wake := n.after(id)
		for _, x := range list {
			b, err := json.Marshal(x)
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			id = x.ID
		}
		if c.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-wake:
		}
	}
}
