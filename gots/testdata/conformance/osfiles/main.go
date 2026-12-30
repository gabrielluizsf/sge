// The corners of os that a runtime's file system may answer differently:
// removing an empty directory, a link and a full one, the permissions of
// what is made, and a negative size or offset.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

func perm(path string) fs.FileMode {
	info, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	return info.Mode().Perm()
}

func main() {
	dir, err := os.MkdirTemp("", "gots-osfiles-*")
	fmt.Println("temp dir:", err == nil, perm(dir))
	defer os.RemoveAll(dir)

	empty := filepath.Join(dir, "empty")
	fmt.Println("mkdir:", os.Mkdir(empty, 0o700))
	fmt.Println("remove empty dir:", os.Remove(empty))
	_, err = os.Stat(empty)
	fmt.Println("gone:", errors.Is(err, fs.ErrNotExist))

	full := filepath.Join(dir, "full")
	os.Mkdir(full, 0o700)
	file := filepath.Join(full, "file")
	fmt.Println("write:", os.WriteFile(file, []byte("hello"), 0o600), perm(file))
	fmt.Println("write again:", os.WriteFile(file, []byte("hello"), 0o640), perm(file))
	fmt.Println("remove full dir refused:", os.Remove(full) != nil)

	link := filepath.Join(dir, "link")
	fmt.Println("symlink:", os.Symlink(full, link))
	fmt.Println("remove link:", os.Remove(link))
	_, err = os.Stat(file)
	fmt.Println("target kept:", err == nil)

	tmp, err := os.CreateTemp(dir, "t*")
	fmt.Println("temp file:", err == nil, perm(tmp.Name()))
	tmp.Close()

	fmt.Println("truncate -1 refused:", os.Truncate(file, -1) != nil)
	f, err := os.OpenFile(file, os.O_RDWR, 0)
	fmt.Println("open:", err)
	defer f.Close()
	fmt.Println("file truncate -1 refused:", f.Truncate(-1) != nil)
	_, err = f.Seek(-1, io.SeekStart)
	fmt.Println("seek -1 refused:", err != nil)
	b, err := os.ReadFile(file)
	fmt.Printf("still %q %v\n", b, err)
}
