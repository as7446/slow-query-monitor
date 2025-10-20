package collectors

import (
	"context"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/model"
)

type Collector interface {
	Start(ctx context.Context, out chan<- model.SlowEvent) error
	Stop() error
}
