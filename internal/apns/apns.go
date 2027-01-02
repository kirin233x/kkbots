// Package apns 把通知直接发给苹果，由苹果送到锁着屏的 iPhone。用户用自己的开发者账号，不经过别的服务器。
package apns

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 苹果的两个入口。用 Xcode 直接装的应用走第二个，商店和 TestFlight 装的走第一个。
const (
	Production  = "https://api.push.apple.com"
	Development = "https://api.sandbox.push.apple.com"
)

// Key 是开发者账号里下载的推送密钥。
type Key struct {
	PEM  string // .p8 文件的内容
	ID   string // 密钥编号，10 位
	Team string // 团队编号，10 位
}

var ten = regexp.MustCompile(`^[A-Z0-9]{10}$`)

func (k Key) parse() (*ecdsa.PrivateKey, error) {
	if !ten.MatchString(k.ID) {
		return nil, errors.New("密钥编号（Key ID）应该是 10 位大写字母和数字")
	}
	if !ten.MatchString(k.Team) {
		return nil, errors.New("团队编号（Team ID）应该是 10 位大写字母和数字")
	}
	bad := errors.New("这不是苹果的推送密钥，要选下载下来的 .p8 文件")
	b, _ := pem.Decode([]byte(k.PEM))
	if b == nil {
		return nil, bad
	}
	p, err := x509.ParsePKCS8PrivateKey(b.Bytes)
	if err != nil {
		return nil, bad
	}
	e, ok := p.(*ecdsa.PrivateKey)
	if !ok || e.Curve.Params().BitSize != 256 {
		return nil, bad
	}
	return e, nil
}

// Note 是要发的一条。
type Note struct {
	ID, Title, Body, Thread string
	Loud                    bool // 要他决定、出错了
}

// To 是发给哪台手机上的哪个应用。
type To struct {
	Token string // 苹果给那台手机的编号
	Topic string // 应用的标识符
	Host  string // 上次发通的入口，空着就两个都试
}

// Client 用一把密钥发通知。
type Client struct {
	key   Key
	priv  *ecdsa.PrivateKey
	http  *http.Client
	hosts []string

	mu    sync.Mutex
	token string
	made  time.Time
}

// New 检查密钥的格式。hosts 空着就用苹果的两个入口。
func New(k Key, hosts ...string) (*Client, error) {
	p, err := k.parse()
	if err != nil {
		return nil, err
	}
	if len(hosts) == 0 {
		hosts = []string{Production, Development}
	}
	t := http.DefaultTransport.(*http.Transport).Clone() // 跟着系统的代理设置走
	t.ForceAttemptHTTP2 = true
	return &Client{key: k, priv: p, hosts: hosts, http: &http.Client{Transport: t, Timeout: 20 * time.Second}}, nil
}

// bearer 签一张通行证。苹果要求 20 分钟到 1 小时换一次，太勤也不行。
func (c *Client) bearer(fresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Since(c.made) < 50*time.Minute && (!fresh || time.Since(c.made) < 20*time.Minute) {
		return c.token, nil
	}
	enc := base64.RawURLEncoding.EncodeToString
	head, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": c.key.ID})
	body, _ := json.Marshal(map[string]any{"iss": c.key.Team, "iat": time.Now().Unix()})
	text := enc(head) + "." + enc(body)
	sum := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, c.priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	c.token, c.made = text+"."+enc(sig), time.Now()
	return c.token, nil
}

// ErrGone 表示那台手机上的应用删了，或者编号换了，不用再发。
var ErrGone = errors.New("手机上的应用已经删掉，或者换过了")

// Payload 是发给苹果的内容。
func Payload(n Note) []byte {
	level := "active"
	if !n.Loud {
		level = "passive"
	}
	aps := map[string]any{"alert": map[string]string{"title": clip(n.Title, 120), "body": clip(n.Body, 600)}, "thread-id": n.Thread, "interruption-level": level}
	if n.Loud {
		aps["sound"] = "default"
	}
	b, _ := json.Marshal(map[string]any{"aps": aps, "chat": n.Thread})
	return b
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Send 发一条，返回发通的入口，下次直接用。
func (c *Client) Send(ctx context.Context, to To, n Note) (string, error) {
	hosts := c.hosts
	if to.Host != "" {
		hosts = append([]string{to.Host}, hosts...)
	}
	tried := map[string]bool{}
	var last error
	for _, h := range hosts {
		if tried[h] {
			continue
		}
		tried[h] = true
		reason, err := c.post(ctx, h, to, n, false)
		if reason == "ExpiredProviderToken" {
			reason, err = c.post(ctx, h, to, n, true)
		}
		if err == nil {
			return h, nil
		}
		// 编号属于另一个入口时苹果就是这么回的，换一个再试。
		if reason == "BadDeviceToken" || reason == "BadEnvironmentKeyIdInToken" {
			if last == nil || reason != "BadDeviceToken" {
				last = err
			}
			continue
		}
		return "", err
	}
	return "", last
}

func (c *Client) post(ctx context.Context, host string, to To, n Note, fresh bool) (string, error) {
	bearer, err := c.bearer(fresh)
	if err != nil {
		return "", err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/3/device/"+to.Token, bytes.NewReader(Payload(n)))
	if err != nil {
		return "", errors.New("手机的推送编号不对")
	}
	h := r.Header
	h.Set("authorization", "bearer "+bearer)
	h.Set("apns-topic", to.Topic)
	h.Set("apns-push-type", "alert")
	h.Set("apns-expiration", strconv.FormatInt(time.Now().Add(12*time.Hour).Unix(), 10))
	h.Set("apns-collapse-id", n.ID)
	if !n.Loud {
		h.Set("apns-priority", "5")
	}
	res, err := c.http.Do(r)
	if err != nil {
		return "", errors.New("连不上苹果的推送服务器，看看电脑的网络")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		return "", nil
	}
	var out struct{ Reason string }
	_ = json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&out)
	return out.Reason, explain(res.StatusCode, out.Reason)
}

func explain(code int, reason string) error {
	switch reason {
	case "Unregistered", "ExpiredToken":
		return ErrGone
	case "BadDeviceToken":
		return errors.New("苹果不认这台手机。在手机上重新打开一次应用再试")
	case "InvalidProviderToken", "MissingProviderToken", "ExpiredProviderToken", "UnrelatedKeyIdInToken":
		return errors.New("苹果不认这把密钥。检查密钥编号和团队编号，密钥有没有被撤销；电脑的时间也要准")
	case "DeviceTokenNotForTopic", "BadTopic", "TopicDisallowed":
		return errors.New("这把密钥管不到手机上的应用。密钥和手机应用要用同一个开发者账号")
	case "BadEnvironmentKeyIdInToken":
		return errors.New("这把密钥只能用在另一种环境。建密钥时环境要选 Sandbox & Production")
	case "TooManyRequests", "TooManyProviderTokenUpdates":
		return errors.New("发得太勤，苹果让歇一会儿")
	}
	return fmt.Errorf("苹果没有收下（%d %s）", code, strings.TrimSpace(reason))
}
