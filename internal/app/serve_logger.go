package app

import "github.com/mockctl-hq/mockctl/internal/shared"

// log returns the server's structured logger (Batch 5: lifecycle/reload
// notices go through slog instead of naked fmt.Print*). It falls back to
// the package slog logger for manually constructed servers in tests.
func (s *HeadlessServer) log() shared.Logger {
	if s != nil && s.logger != nil {
		return s.logger
	}
	return &slogLogger{}
}
