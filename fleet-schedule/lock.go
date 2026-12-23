package main

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// Lock is an update lock: while the file exists, balena downloads new releases but does not
// start them. See https://docs.balena.io/learn/deploy/release-strategy/update-locking
type Lock struct{ path string }

// balenaUser is who owns the file when balena itself made it, while it is updating.
const balenaUser = 65534

func (l Lock) Set(held bool) error {
	if !held {
		info, err := os.Lstat(l.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !ours(info) {
			return nil
		}
		return os.Remove(l.path)
	}
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil // held already, by us or by balena
	}
	if err != nil {
		return err
	}
	return file.Close()
}

// Held says whether the lock is there and is our own. balena removes its own lock when it has
// finished updating, and then nothing holds updates back until we take ours.
func (l Lock) Held() bool {
	info, err := os.Lstat(l.path)
	return err == nil && ours(info)
}

func ours(info fs.FileInfo) bool {
	owner, ok := info.Sys().(*syscall.Stat_t)
	return !ok || owner.Uid != balenaUser
}
