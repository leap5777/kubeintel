package ingestion

import "context"

type Node struct {
	Name         string
	Dependencies []string
	Run          func(ctx context.Context) error
}
