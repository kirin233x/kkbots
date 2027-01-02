package remote

import (
	"net/netip"
	"os"
	"regexp"
	"testing"
)

// 每个接口都要说清手机能不能用，新加的不能忘。
func TestEveryCallIsDecided(t *testing.T) {
	b, err := os.ReadFile("../web/web.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, line := range regexp.MustCompile(`(?m)^	case ("[a-zA-Z]+"(, )?)+:`).FindAllString(string(b), -1) {
		for _, m := range regexp.MustCompile(`"([a-zA-Z]+)"`).FindAllStringSubmatch(line, -1) {
			n := m[1]
			found[n] = true
			if Allowed[n] == Denied[n] {
				t.Errorf("接口 %s 没说清手机能不能用", n)
			}
		}
	}
	for n := range Allowed {
		if !found[n] {
			t.Errorf("没有接口 %s", n)
		}
	}
	if len(found) < 60 {
		t.Fatal("没读全", len(found))
	}
}

func TestNear(t *testing.T) {
	for a, want := range map[string]bool{"127.0.0.1": true, "192.168.1.5": true, "10.0.0.2": true, "100.101.1.2": true, "::ffff:192.168.1.5": true, "fe80::1%en0": true, "fd7a:115c:a1e0::1": true, "8.8.8.8": false, "100.128.0.1": false, "2001:db8::1": false} {
		if near(netip.MustParseAddr(a)) != want {
			t.Error(a)
		}
	}
}
