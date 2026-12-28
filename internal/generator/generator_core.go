package generator

import (
	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

type MockGenerator struct {
	logger   shared.Logger
	provider shared.ValueProvider
}

func NewMockGenerator(l shared.Logger, p shared.ValueProvider) *MockGenerator {
	return &MockGenerator{logger: l, provider: p}
}

type OverrideMerger interface {
	MergeOverrides(def *RuntimeDefinition, ctx *project.WorkspaceContext) error
}
