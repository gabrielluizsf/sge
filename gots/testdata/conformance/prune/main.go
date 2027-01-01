// Prune uses the standard library by the ways that do not say a method's
// name where it is called: an interface asked for at run time, one promoted
// from an embedded field, a method value, and a generic function.
package main

import (
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"
)

type counted struct {
	*strings.Reader
	n int
}

func (c *counted) Read(p []byte) (int, error) {
	c.n++
	return c.Reader.Read(p)
}

type byLen []string

func (b byLen) Len() int           { return len(b) }
func (b byLen) Less(i, j int) bool { return len(b[i]) < len(b[j]) }
func (b byLen) Swap(i, j int)      { b[i], b[j] = b[j], b[i] }

type writer[W io.Writer] struct{ to W }

func (w writer[W]) say(s string) { io.WriteString(w.to, s) }

func main() {
	var out bytes.Buffer
	c := &counted{Reader: strings.NewReader("one two three")}
	var r io.Reader = c
	if s, ok := r.(io.Seeker); ok {
		at, err := s.Seek(4, io.SeekStart)
		fmt.Println(at, err)
	}
	if w, ok := r.(io.WriterTo); ok {
		n, err := w.WriteTo(&out)
		fmt.Println(n, err, out.String())
	}
	out.Reset()
	writer[*bytes.Buffer]{&out}.say("said")
	put := out.WriteByte
	put('!')
	fmt.Println(&out, out.Len())
	words := byLen{"three", "a", "to"}
	sort.Sort(sort.Reverse(words))
	fmt.Println(words, strings.ToUpper("up"))
	_, isCloser := r.(io.Closer)
	fmt.Println(isCloser)
}
