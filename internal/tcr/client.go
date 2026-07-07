package tcr

import (
	"context"

	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

type Client interface {
	ListChartVersions(ctx context.Context, namespace string, repository string) ([]model.ChartVersion, error)
	Exists(ctx context.Context, id model.SourceIdentity) (bool, error)
	Delete(ctx context.Context, id model.SourceIdentity) (DeleteResult, error)
}

type DeleteResult struct {
	AuditID *string
}
