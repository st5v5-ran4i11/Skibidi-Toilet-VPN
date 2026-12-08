package model

// Package model reserves the Core-facing model namespace. Runtime node models remain
// in internal/model until the compatibility migration is complete.
type RunRequest struct {
	NetworkMode                                             string
	Services                                                []string
	FetcherWorkers, TCPWorkers, DeepWorkers, DeepTimeoutSec int
	RunShareServer                                          bool
}
