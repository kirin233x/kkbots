package core

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/kirin233x/kkbots/internal/backend"
	"github.com/kirin233x/kkbots/internal/model"
)

// BackendInfo 告诉界面有哪些后端可选。
type BackendInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Found    bool   `json:"found"`    // 本机找得到
	Metered  bool   `json:"metered"`  // 查得到额度
	Accounts bool   `json:"accounts"` // 能存几份登录
}

type cachedCatalog struct {
	binary string
	at     time.Time
	value  backend.Catalog
}

// locate 重新找一遍各后端的程序。需要持有锁，或在启动前调用。
func (c *Core) locate() {
	c.found = nil
	for id, b := range c.opt.Backends {
		_, err := b.Locate(c.settings.Paths[id])
		_, metered := b.(backend.Metered)
		_, accounts := b.(backend.Accounts)
		c.found = append(c.found, BackendInfo{ID: id, Name: b.Info().Name, Found: err == nil, Metered: metered, Accounts: accounts})
	}
	sort.Slice(c.found, func(i, j int) bool {
		return c.opt.Backends[c.found[i].ID].Info().Order < c.opt.Backends[c.found[j].ID].Info().Order
	})
}

// Catalog 查一个后端能用的模型和思考强度。结果记十分钟；fresh 表示重新查。
func (c *Core) Catalog(id string, fresh bool) (backend.Catalog, error) {
	c.mu.Lock()
	b, binary, old := c.opt.Backends[id], c.settings.Paths[id], c.catalogs[id]
	env := c.envFor(id)
	c.mu.Unlock()
	if b == nil {
		return backend.Catalog{}, errors.New("没有这个后端")
	}
	if !fresh && old.binary == binary && old.value.Problem == "" && time.Since(old.at) < 10*time.Minute {
		return old.value, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	v, err := b.Catalog(ctx, backend.Request{Workdir: c.opt.DataDir, Env: env, Binary: binary})
	if err != nil {
		return v, err
	}
	if v.Models == nil {
		v.Models = []backend.Model{}
	}
	for i := range v.Models {
		if v.Models[i].Efforts == nil {
			v.Models[i].Efforts = []string{}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.catalogs == nil {
		c.catalogs = map[string]cachedCatalog{}
	}
	c.catalogs[id] = cachedCatalog{binary: binary, at: time.Now(), value: v}
	c.locate()
	return v, nil
}

// savedSettings 兼容早先按后端分开存的路径。
type savedSettings struct {
	model.Settings
	ClaudePath string `json:"claudePath"`
	DshPath    string `json:"dshPath"`
}

func (s savedSettings) current() model.Settings {
	for id, p := range map[string]string{"claude": s.ClaudePath, "dsh": s.DshPath} {
		if p != "" && s.Settings.Paths[id] == "" {
			if s.Settings.Paths == nil {
				s.Settings.Paths = map[string]string{}
			}
			s.Settings.Paths[id] = p
		}
	}
	return s.Settings
}
