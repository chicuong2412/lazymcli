package update

import (
	"errors"
	"os"
	"syscall"
)

func lockUpdate(target string) (func(), error) {
	// Lock the running inode; a second updater must not overwrite a newer binary.
	f, err := os.Open("/proc/self/exe")
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	running, runErr := f.Stat()
	installed, statErr := os.Lstat(target)
	if runErr != nil || statErr != nil || !installed.Mode().IsRegular() || !os.SameFile(running, installed) {
		f.Close()
		return nil, errors.New("installed binary changed; restart lazymcli")
	}
	if installed.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || installed.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		f.Close()
		return nil, errors.New("binary is not a user-owned standalone install")
	}
	return func() { f.Close() }, nil
}
