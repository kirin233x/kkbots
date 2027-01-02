package apns

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func key(t *testing.T) (Key, *ecdsa.PrivateKey) {
	t.Helper()
	p, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := x509.MarshalPKCS8PrivateKey(p)
	return Key{PEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})), ID: "ABC1234567", Team: "TEAM123456"}, p
}

// apple 是假的苹果：查通行证、记下收到的，按 reply 回。
func apple(t *testing.T, pub *ecdsa.PublicKey, reply func(r *http.Request) (int, string)) (*httptest.Server, *[]string) {
	var got []string
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.Header.Get("authorization"), "bearer "), ".")
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if r.ProtoMajor != 2 || len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
			t.Error("苹果只收 HTTP/2，签名要对", r.Proto)
		}
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.URL.Path+" "+r.Header.Get("apns-topic")+" "+string(b))
		code, reason := reply(r)
		w.WriteHeader(code)
		if reason != "" {
			_ = json.NewEncoder(w).Encode(map[string]string{"reason": reason})
		}
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s, &got
}

func TestSend(t *testing.T) {
	k, p := key(t)
	prod, a := apple(t, &p.PublicKey, func(*http.Request) (int, string) { return 400, "BadDeviceToken" })
	dev, b := apple(t, &p.PublicKey, func(r *http.Request) (int, string) {
		if r.Header.Get("apns-push-type") != "alert" || r.Header.Get("apns-collapse-id") != "7" || r.Header.Get("apns-expiration") == "" {
			t.Error(r.Header)
		}
		return 200, ""
	})
	c, err := New(k, prod.URL, dev.URL)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = dev.Client().Transport
	c.http.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify = true
	to := To{Token: "abcd", Topic: "com.x"}
	h, err := c.Send(context.Background(), to, Note{ID: "7", Title: "开发", Body: "想要推送代码", Thread: "g1", Loud: true})
	if err != nil || h != dev.URL || len(*a) != 1 || len(*b) != 1 {
		t.Fatal("Xcode 装的应用属于另一个入口，要自己换", h, err)
	}
	if !strings.HasPrefix((*b)[0], "/3/device/abcd com.x ") || !strings.Contains((*b)[0], `"chat":"g1"`) || !strings.Contains((*b)[0], `"sound":"default"`) {
		t.Fatal((*b)[0])
	}
	to.Host = h
	if _, err = c.Send(context.Background(), to, Note{ID: "7"}); err != nil || len(*a) != 1 {
		t.Fatal("记住发通的入口", err)
	}
	first, _ := c.bearer(false)
	if again, _ := c.bearer(true); again != first {
		t.Fatal("20 分钟内不能换通行证")
	}
	c.made = time.Now().Add(-51 * time.Minute)
	if next, _ := c.bearer(false); next == first {
		t.Fatal("快到一小时要换")
	}
}

func TestProblems(t *testing.T) {
	k, p := key(t)
	reason := ""
	s, _ := apple(t, &p.PublicKey, func(*http.Request) (int, string) { return 403, reason })
	c, _ := New(k, s.URL)
	c.http.Transport = s.Client().Transport
	for r, want := range map[string]string{"Unregistered": "删掉", "InvalidProviderToken": "不认这把密钥", "DeviceTokenNotForTopic": "同一个开发者账号", "BadDeviceToken": "不认这台手机", "BadEnvironmentKeyIdInToken": "环境", "怪": "403 怪"} {
		reason = r
		if _, err := c.Send(context.Background(), To{Token: "a"}, Note{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Error(r, err)
		}
	}
	s.Close()
	if _, err := c.Send(context.Background(), To{Token: "a"}, Note{}); err == nil || !strings.Contains(err.Error(), "连不上苹果") {
		t.Error(err)
	}
	for _, bad := range []Key{{PEM: "x", ID: k.ID, Team: k.Team}, {PEM: k.PEM, ID: "abc", Team: k.Team}, {PEM: k.PEM, ID: k.ID}} {
		if _, err := New(bad); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Error(err)
		}
	}
	if b := Payload(Note{Title: strings.Repeat("长", 5000), Body: strings.Repeat("长", 5000)}); len(b) > 4096 {
		t.Error("苹果最多收 4 KB", len(b))
	}
}
