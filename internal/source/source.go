package source

import (
	"context"

	"github.com/kaixin88/qidianpansou/internal/model"
)

// SearchSource is the unified interface implemented by static shard engines and PanSou plugins.
type SearchSource interface {
	ID() string
	Name() string
	Type() string
	Priority() int
	Search(ctx context.Context, req model.SearchRequest) model.SourceResult
}
