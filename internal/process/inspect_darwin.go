//go:build darwin

package process

import (
	"errors"
	"os/exec"
)

// inspect reads macOS's listening TCP sockets through lsof.
//
// macOS has no /proc, and the socket table is only reachable through the
// libproc API or a system call that Go's standard library does not expose
// without cgo. What macOS does ship is lsof, whose `-nP -iTCP -sTCP:LISTEN`
// filter answers exactly the question this package asks. Like the Windows
// adapter it is a read-only query run directly with an argument vector, no
// shell involved, and it needs no elevation to see the user's own processes.
//
// lsof exits 1 when its filter matched nothing, which is an empty machine
// rather than a failure, so that one outcome is read as "no listeners". Every
// other failure — a sandbox that denies process information, a truncated
// table — is returned, and SnapshotOf turns it into the PROC-001 note instead
// of claiming nothing is listening.
func inspect() ([]Listener, error) {
	out, err := exec.Command("lsof", "-nP", "-iTCP", "-sTCP:LISTEN").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
			return nil, nil
		}
		return nil, err
	}
	return parseLsof(string(out)), nil
}
