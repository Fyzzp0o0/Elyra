package handler

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeSocks5 实现探测所需的最小 socks5 服务端:协商(可选用户名
// 密码)→ CONNECT 应答 → 与后端双向转发。
func fakeSocks5(t *testing.T, user, pass string, rejectAuth, rejectConnect bool) (addr string, closeFn func()) {
	t.Helper()
	back := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 512)
				if _, err := io.ReadFull(c, buf[:2]); err != nil {
					return
				}
				n := int(buf[1])
				if _, err := io.ReadFull(c, buf[:n]); err != nil {
					return
				}
				if rejectAuth {
					_, _ = c.Write([]byte{0x05, 0xFF})
					return
				}
				_, _ = c.Write([]byte{0x05, 0x02}) // 要求用户名密码
				if _, err := io.ReadFull(c, buf[:2]); err != nil {
					return
				}
				ulen, plen := int(buf[1]), 0
				if _, err := io.ReadFull(c, buf[:ulen]); err != nil {
					return
				}
				gotU := string(buf[:ulen])
				if _, err := io.ReadFull(c, buf[:1]); err != nil {
					return
				}
				plen = int(buf[0])
				if _, err := io.ReadFull(c, buf[:plen]); err != nil {
					return
				}
				gotP := string(buf[:plen])
				if gotU != user || gotP != pass {
					_, _ = c.Write([]byte{0x01, 0x01})
					return
				}
				_, _ = c.Write([]byte{0x01, 0x00})
				// CONNECT 请求
				if _, err := io.ReadFull(c, buf[:4]); err != nil {
					return
				}
				atyp := buf[3]
				skip := 0
				switch atyp {
				case 0x01:
					skip = 4
				case 0x03:
					if _, err := io.ReadFull(c, buf[:1]); err != nil {
						return
					}
					skip = int(buf[0])
				}
				if _, err := io.ReadFull(c, buf[:skip+2]); err != nil {
					return
				}
				if rejectConnect {
					_, _ = c.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
					return
				}
				_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
				backConn, err := net.Dial("tcp", back.Listener.Addr().String())
				if err != nil {
					return
				}
				defer backConn.Close()
				go func() { _, _ = io.Copy(backConn, c) }()
				_, _ = io.Copy(c, backConn)
			}(c)
		}
	}()
	return ln.Addr().String(), func() {
		_ = ln.Close()
		back.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

func TestSocks5VerifyFullPath(t *testing.T) {
	oldTarget, oldTLS := socks5VerifyTarget, socks5VerifyTLSConfig
	defer func() { socks5VerifyTarget, socks5VerifyTLSConfig = oldTarget, oldTLS }()
	socks5VerifyTLSConfig = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}

	t.Run("完整数据通路通过", func(t *testing.T) {
		addr, closeFn := fakeSocks5(t, "u", "p", false, false)
		defer closeFn()
		socks5VerifyTarget = addr
		c, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		warn, err := socks5Verify(t.Context(), c, "u", "p")
		if err != nil || warn != "" {
			t.Fatalf("warn=%q err=%v, want clean success", warn, err)
		}
	})
	t.Run("认证失败", func(t *testing.T) {
		addr, closeFn := fakeSocks5(t, "u", "p", true, false)
		defer closeFn()
		socks5VerifyTarget = addr
		c, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if _, err := socks5Verify(t.Context(), c, "u", "p"); err == nil {
			t.Fatal("want auth error, got nil")
		}
	})
	t.Run("CONNECT 被拒仅警告", func(t *testing.T) {
		addr, closeFn := fakeSocks5(t, "u", "p", false, true)
		defer closeFn()
		socks5VerifyTarget = addr
		c, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		warn, err := socks5Verify(t.Context(), c, "u", "p")
		if err != nil || warn == "" {
			t.Fatalf("warn=%q err=%v, want warning without error", warn, err)
		}
	})
}
