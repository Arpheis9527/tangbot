package main

import (
	"context"
	"net"
	"time"
)

// setupAndroidResolver 解决安卓上没有 /etc/resolv.conf 的问题：
// 纯 Go 解析器默认读不到 DNS 配置，这里显式用公共 DNS。
func setupAndroidResolver() {
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: 4 * time.Second}
			var last error
			for _, server := range []string{"8.8.8.8:53", "1.1.1.1:53", "223.5.5.5:53", "9.9.9.9:53"} {
				c, err := d.DialContext(ctx, "udp", server)
				if err == nil {
					return c, nil
				}
				last = err
			}
			if last == nil {
				last = &net.DNSError{Err: "no dns server", Name: address}
			}
			return nil, last
		},
	}
}
