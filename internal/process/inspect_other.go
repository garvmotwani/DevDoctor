//go:build !windows && !linux && !darwin

package process

// inspect is the honest answer for every platform without an adapter: this
// build cannot see listening sockets yet.
//
// Windows, Linux and macOS each ship a read-only query that answers the
// question, so each has its own file next to this one. For the remaining
// platforms (the BSDs, Solaris, Plan 9) DevDoctor would be guessing, so it
// reports the gap as a limitation through SnapshotOf and keeps the rest of the
// scan working rather than claiming a machine with nothing listening.
func inspect() ([]Listener, error) {
	return nil, ErrUnsupported
}
