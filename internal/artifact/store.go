package artifact

import (
	"context"

	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

type Store interface {
	GetLatest(ctx context.Context) (model.Whitelist, error)
	PutHistory(ctx context.Context, key string, whitelist model.Whitelist) error
	PutLatest(ctx context.Context, whitelist model.Whitelist) error
	VerifyLatestContains(ctx context.Context, ids []model.SourceIdentity) error
}
