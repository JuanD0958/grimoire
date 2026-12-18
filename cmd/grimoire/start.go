package main

import "github.com/JuanD0958/grimoire/internal/adapters/fsstore"

// startUnderLock takes the single-instance lock and only then brings the
// protected workflows' runtime copy in line with the embedded one. The order
// matters: Init runs before the lock, so a second launch that the lock is
// about to refuse must not be able to replace the copy a running instance
// reads. When the lock is refused, nothing is synced.
//
// A sync failure is returned separately from err because it must not stop
// start: the protected workflow reports it when it is loaded (spec R2.S6), and
// the caller logs it. On success the caller owns the lock and must Release it.
func startUnderLock(home *fsstore.Home) (lock *fsstore.Lock, syncErr, err error) {
	lock, err = fsstore.AcquireLock(home.LockPath())
	if err != nil {
		return nil, nil, err
	}
	return lock, home.SyncProtected(), nil
}
