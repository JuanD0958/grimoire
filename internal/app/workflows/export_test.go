package workflows

// HoldInstalls takes the install lock (as an install does) and returns the
// function that releases it, so tests can check what waits for it.
func (s *Service) HoldInstalls() (release func()) {
	s.installMu.Lock()
	return s.installMu.Unlock
}
