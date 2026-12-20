package box

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// sandboxDevices are the device nodes a sandboxed program may legitimately use.
var sandboxDevices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom"}

// deviceBindFlags returns extra isolate --dir rules for device nodes that are
// mount points of their own.
//
// isolate binds /dev into the box non-recursively. On a normal host every node
// lives on the /dev filesystem itself, so that is enough. In an unprivileged
// LXC container, though, /dev is a tmpfs holding mode-000 placeholder files,
// and the real nodes are bind-mounted over them one by one; a non-recursive
// bind sees only the placeholders, and even `--stdin=/dev/null` fails with
// "Permission denied". Binding each such node explicitly restores exactly the
// devices above and nothing else. On a host where no node is a mount point the
// result is empty and the isolate command line is unchanged.
var deviceBindFlags = sync.OnceValue(func() []string {
	return deviceBindFlagsFor(sandboxDevices)
})

func deviceBindFlagsFor(devices []string) []string {
	var flags []string
	for _, dev := range devices {
		if isSeparatelyMountedCharDevice(dev) {
			flags = append(flags, "--dir="+dev+"="+dev+":dev")
		}
	}
	return flags
}

// isSeparatelyMountedCharDevice reports whether path is a character device on
// a different filesystem than its parent directory.
func isSeparatelyMountedCharDevice(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return false
	}
	st, ok1 := fi.Sys().(*syscall.Stat_t)
	pst, ok2 := parent.Sys().(*syscall.Stat_t)
	return ok1 && ok2 && st.Dev != pst.Dev
}
