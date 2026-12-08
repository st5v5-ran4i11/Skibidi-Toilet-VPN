package pipeline

import "context"

type Stage interface{ Run(context.Context) error }
type Result struct {
	Processed int
	Success   int
	Failed    int
}
