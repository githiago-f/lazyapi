package script

import (
	"crypto/rand"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// polyfills is the native half of polyfills.js.
func (b *bridge) polyfills() map[string]any {
	start := time.Now()
	obj := b.timerFuncs()
	obj["now"] = func() float64 { return float64(time.Since(start).Microseconds()) / 1000 }
	obj["randomBytes"] = func(n int) []any {
		buf := make([]byte, max(n, 0))
		_, _ = rand.Read(buf)
		out := make([]any, len(buf))
		for i, c := range buf {
			out[i] = int(c)
		}
		return out
	}
	obj["randomUUID"] = func() string {
		var u [16]byte
		_, _ = rand.Read(u[:])
		u[6] = u[6]&0x0f | 0x40
		u[8] = u[8]&0x3f | 0x80
		return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:])
	}
	obj["parseURL"] = func(href, base string) map[string]any {
		parts, err := parseURL(href, base)
		if err != nil {
			panic(b.vm.NewTypeError(err.Error()))
		}
		return parts
	}
	return obj
}

// parseURL splits an absolute URL (href resolved against base) into the
// fields of a WHATWG URL object.
func parseURL(href, base string) (map[string]any, error) {
	invalid := fmt.Errorf("invalid URL: %q", href)
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return nil, invalid
	}
	if base != "" {
		bu, err := url.Parse(strings.TrimSpace(base))
		if err != nil || bu.Scheme == "" {
			return nil, fmt.Errorf("invalid base URL: %q", base)
		}
		u = bu.ResolveReference(u)
	}
	if u.Scheme == "" || (u.Opaque == "" && u.Host == "" && special(u.Scheme)) {
		return nil, invalid
	}
	hostname := strings.ToLower(u.Hostname())
	port := u.Port()
	if defaultPorts[u.Scheme] == port {
		port = ""
	}
	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host += ":" + port
	}
	path := u.EscapedPath()
	if u.Opaque != "" {
		path = u.Opaque
	} else if path == "" && special(u.Scheme) {
		path = "/"
	}
	search := ""
	if u.RawQuery != "" {
		search = "?" + u.RawQuery
	}
	hash := ""
	if u.Fragment != "" {
		hash = "#" + u.EscapedFragment()
	}
	user, pass := "", ""
	if u.User != nil {
		user = url.PathEscape(u.User.Username())
		if p, ok := u.User.Password(); ok {
			pass = url.PathEscape(p)
		}
	}
	return map[string]any{
		"protocol": strings.ToLower(u.Scheme) + ":",
		"username": user, "password": pass,
		"host": host, "hostname": hostname, "port": port,
		"pathname": path, "search": search, "hash": hash,
	}, nil
}

var defaultPorts = map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}

func special(scheme string) bool {
	_, ok := defaultPorts[strings.ToLower(scheme)]
	return ok
}
