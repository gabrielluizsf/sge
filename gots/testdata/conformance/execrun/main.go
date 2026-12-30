// Running programs: output past a megabyte, how one that fails or is
// killed by a signal ends, and one that is not there.
package main

import (
	"fmt"
	"os/exec"
)

func main() {
	out, err := exec.Command("head", "-c", "3000000", "/dev/zero").Output()
	fmt.Println("large:", len(out), err)
	fmt.Println("status:", exec.Command("sh", "-c", "exit 3").Run())
	fmt.Println("signal:", exec.Command("sh", "-c", "kill -TERM $$").Run())
	fmt.Println("killed:", exec.Command("sh", "-c", "kill -KILL $$").Run())
	fmt.Println("missing:", exec.Command("gots-no-such-program").Run() != nil)
	missing := exec.Command("sh", "-c", "exit 0")
	missing.Dir = "/gots/no/such/directory"
	fmt.Println("missing dir:", missing.Run() != nil)
}
