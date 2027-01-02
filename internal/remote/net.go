package remote

import (
	"net"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
)

var tailnet = netip.MustParsePrefix("100.64.0.0/10")

// near 说一个地址是不是自己人的网络：本机、局域网、Tailscale。公网来的一律不理。
func near(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || tailnet.Contains(a)
}

// addrs 列出手机能用的地址：局域网在前，然后是 .local 名字（路由器换了地址也找得到），最后 Tailscale。
func addrs(port int) []string {
	var lan, tail []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || virtual(i.Name) {
			continue
		}
		list, _ := i.Addrs()
		for _, x := range list {
			p, err := netip.ParsePrefix(x.String())
			if err != nil || !p.Addr().Is4() {
				continue
			}
			switch a := p.Addr(); {
			case tailnet.Contains(a):
				tail = append(tail, a.String())
			case a.IsPrivate():
				lan = append(lan, a.String())
			}
		}
	}
	sort.Strings(lan)
	out := lan[:min(len(lan), 4)]
	if h := hostname(); h != "" && len(lan) > 0 {
		out = append(out, h+".local")
	}
	out = append(out, tail...)
	for i, a := range out {
		out[i] = net.JoinHostPort(a, strconv.Itoa(port))
	}
	return out
}

// virtual 认出虚拟机、容器的网卡，手机连不到那里。
func virtual(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "vmnet", "vboxnet", "bridge", "virbr", "vEthernet", "llw", "awdl", "anpi"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func hostname() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	for _, r := range h {
		if r != '-' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return ""
		}
	}
	return h
}
