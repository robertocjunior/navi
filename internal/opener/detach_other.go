//go:build !unix

package opener

import "os/exec"

func detach(*exec.Cmd) {}
