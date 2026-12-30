// TCP's corners: a half-closed connection that still carries the answer,
// a peer that resets while being written to, the errors of an address
// already taken and of a Unix socket that is not there, and listening on
// a host name.
package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	fmt.Println("listen:", err)
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		req, _ := io.ReadAll(c)
		fmt.Fprintf(c, "got %q", req)
	}()
	c, err := net.Dial("tcp", l.Addr().String())
	fmt.Println("dial:", err)
	c.Write([]byte("question"))
	fmt.Println("close write:", c.(*net.TCPConn).CloseWrite())
	answer, err := io.ReadAll(c)
	fmt.Println(string(answer), err)
	c.Close()

	_, err = net.Listen("tcp", l.Addr().String())
	fmt.Println("in use:", errors.Is(err, syscall.EADDRINUSE))

	gone := make(chan bool)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
		c.Close()
		gone <- true
	}()
	c, err = net.Dial("tcp", l.Addr().String())
	c.Write([]byte("never read"))
	<-gone
	time.Sleep(50 * time.Millisecond)
	failed := false
	for range 100 {
		if _, err := c.Write(make([]byte, 1024)); err != nil {
			failed = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	fmt.Println("write after reset fails:", failed)
	c.Close()

	_, err = net.Dial("unix", filepath.Join(os.TempDir(), "gots-conformance-absent.sock"))
	fmt.Println("no socket:", err != nil)

	named, err := net.Listen("tcp", "localhost:0")
	fmt.Println("listen by name:", err == nil)
	if named != nil {
		named.Close()
	}
}
