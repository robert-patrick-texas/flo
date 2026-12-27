package update

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// prepare makes the folder of the update, and refuses one that another account may write to: whoever can change a kept
// package or a backup could become root with the next way back.
func (u *Updater) prepare() error {
	if err := os.MkdirAll(u.Folder, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(u.Folder)
	if err != nil {
		return err
	}
	owner := info.Sys().(*syscall.Stat_t).Uid
	if !info.IsDir() || int(owner) != os.Geteuid() || info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("only root may write to %s, and it must be a folder: chown root:root %[1]s && chmod 0700 %[1]s", u.Folder)
	}
	return nil
}

// errBusy is a second update at the same time.
var errBusy = errors.New("another flo self-update is running: wait until it is done")

// lock lets one update run at a time. It goes with the program, also when that is killed.
func (u *Updater) lock() (unlock func(), err error) {
	if err := u.prepare(); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(u.Folder, "lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close() // it was never used
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, err
	}
	return func() { _ = f.Close() }, nil // closing gives the lock back
}
