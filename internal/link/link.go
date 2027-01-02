// Package link 是电脑和手机两头都要用的：钥匙、二维码、来回传的几样东西。
//
// 两头各有一把自己的钥匙，用 TLS 1.3 互相认：手机扫码时记下电脑的公钥，电脑记下手机的公钥。
// 不靠证书机构，不经过别人的服务器。
package link

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/url"
	"strings"
	"time"
)

// NewKey 生成一把钥匙，返回 PEM。
func NewKey() (string, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	b, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})), nil
}

// Certificate 用钥匙现做一张自签名证书。认的是公钥，证书里别的内容没有意义。
func Certificate(key string) (tls.Certificate, error) {
	var none tls.Certificate
	block, _ := pem.Decode([]byte(key))
	if block == nil {
		return none, errors.New("钥匙文件坏了")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return none, errors.New("钥匙文件坏了")
	}
	k, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return none, errors.New("钥匙文件坏了")
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "kkbots"}, NotBefore: time.Unix(0, 0), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
	if err != nil {
		return none, err
	}
	leaf, err := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k, Leaf: leaf}, err
}

// Print 是公钥的指纹。
func Print(c *x509.Certificate) string {
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// ClientTLS 是手机这头的设置：只认指纹对得上的那台电脑。
func ClientTLS(cert tls.Certificate, print string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, NextProtos: []string{"h2"},
		InsecureSkipVerify: true, // 不查证书机构，下面按指纹认
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 || Print(s.PeerCertificates[0]) != print {
				return ErrStranger
			}
			return nil
		},
	}
}

// ErrStranger 表示连上的不是绑定时的那台电脑。
var ErrStranger = errors.New("这不是绑定过的那台电脑")

// Invite 是二维码里的内容。
type Invite struct {
	Name  string   // 电脑的名字
	Addrs []string // 能连到它的地址，先试前面的
	Print string   // 电脑公钥的指纹
	Code  string   // 一次性的绑定码
}

// String 把它写成一个链接。用手机自带的相机扫也能打开应用。
func (i Invite) String() string {
	q := url.Values{"v": {"1"}, "n": {i.Name}, "a": {strings.Join(i.Addrs, ",")}, "k": {i.Print}, "c": {i.Code}}
	return "kkbots://pair?" + q.Encode()
}

// ParseInvite 读二维码。
func ParseInvite(s string) (Invite, error) {
	bad := errors.New("这不是 kkbots 的绑定二维码")
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "kkbots" || u.Host != "pair" {
		return Invite{}, bad
	}
	q := u.Query()
	i := Invite{Name: q.Get("n"), Print: q.Get("k"), Code: q.Get("c")}
	if q.Get("v") == "" || q.Get("c") == "" || q.Get("k") == "" {
		return Invite{}, errors.New("链接不完整，重新复制一次")
	}
	if q.Get("v") != "1" {
		return Invite{}, errors.New("电脑和手机的版本对不上，都更新一下再试")
	}
	for _, a := range strings.Split(q.Get("a"), ",") {
		if _, port, err := net.SplitHostPort(a); err == nil && port != "" {
			i.Addrs = append(i.Addrs, a)
		}
	}
	if len(i.Addrs) == 0 || len(i.Print) != 43 || i.Code == "" {
		return Invite{}, bad
	}
	return i, nil
}

// Hello 是手机每次连上先问的：电脑现在的地址、界面有没有更新。
type Hello struct {
	Addrs []string `json:"addrs"`
	UI    string   `json:"ui"`
	Push  bool     `json:"push"` // 电脑会通过苹果推送，手机不用自己弹
}

// Note 是一条要告诉手机的事。
type Note struct {
	ID     int64     `json:"id"`
	Kind   string    `json:"kind"` // decide、done、error
	Title  string    `json:"title"`
	Body   string    `json:"body"`
	ChatID string    `json:"chatId"`
	At     time.Time `json:"at"`
}
