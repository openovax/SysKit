//go:build !windows

package service

// A process on Unix dies with the app's own StopAll call; there is no job
// object to join.
func assignTunnelJob(int) {}

func closeTunnelJob() {}
