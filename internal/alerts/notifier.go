package alerts

import (
	"context"
	"stash.shangyuanlabs.com/ops/slow-query-alert/internal/model"
)

type Notifier interface {
	Notify(ctx context.Context, e model.SlowEvent) error
}
