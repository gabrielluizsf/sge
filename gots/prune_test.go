package gots

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrune: a program that uses a little of the standard library is
// written with that little, and with what reaches it only by an interface,
// by a method value or as a package is initialized.
func TestPrune(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	if _, err := Transpile(Options{Dir: ".", Out: out, Patterns: []string{"./testdata/conformance/prune"}}); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(out, "_gots/std", p, "mod.ts"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	has := func(p string, names ...string) {
		src := read(p)
		for _, n := range names {
			if !strings.Contains(src, n) {
				t.Errorf("%s lost %q, which is used", p, n)
			}
		}
	}
	hasNot := func(p string, names ...string) {
		src := read(p)
		for _, n := range names {
			if strings.Contains(src, n) {
				t.Errorf("%s keeps %q, which nothing uses", p, n)
			}
		}
	}
	has("strings", "export function ToUpper", "class Reader", "$$Read(")
	hasNot("strings", "export function Title", "class Replacer")
	has("bytes", "$$Write(", "$$String(")
	hasNot("bytes", "$$ReadRune(", "export function ContainsAny")
	if _, err := os.Stat(filepath.Join(out, "_gots/std/net/http/mod.ts")); err == nil {
		t.Error("net/http is written, which nothing imports")
	}
}

// TestPrunedNamesAreThere: no module of sge's packages names anything that
// the module it imports it from does not export, which only failing as the
// line runs would tell.
func TestPrunedNamesAreThere(t *testing.T) {
	t.Parallel()
	for _, lost := range lostNames(t, engine(t)) {
		t.Error(lost)
	}
}
