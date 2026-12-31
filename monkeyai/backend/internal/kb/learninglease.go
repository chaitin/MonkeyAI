package kb

import (
	"context"
	kbstore "github.com/chaitin/MonkeyCode/monkeyai/backend/storage/kb"
	"time"
)

func withLearningLease(ctx context.Context, interval time.Duration, run, renew func(context.Context) error) error {
	return kbstore.WithLearningLease(ctx, interval, run, renew)
}
