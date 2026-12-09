package main

import (
	"io"
	"net"
	"sync"
	"testing"
)

// freezableProxy forwards TCP connections to target until freeze is called. After
// that it holds every byte, so the server looks hung to its clients, as a paused
// container does.
func freezableProxy(t *testing.T, target string) (addr string, freeze func()) {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	frozen := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() {
		close(release)
		_ = ln.Close()
	})

	pipe := func(dst io.Writer, src io.Reader) {
		buf := make([]byte, 32*1024)
		for {
			n, err := src.Read(buf)
			select {
			case <-frozen:
				<-release // hold the bytes until the test ends
				return
			default:
			}
			if n > 0 {
				if _, werr := dst.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			var d net.Dialer
			server, err := d.DialContext(t.Context(), "tcp", target)
			if err != nil {
				_ = client.Close()
				continue
			}
			go func() {
				<-release
				_ = client.Close()
				_ = server.Close()
			}()
			go pipe(server, client)
			go pipe(client, server)
		}
	}()
	return ln.Addr().String(), func() { once.Do(func() { close(frozen) }) }
}
