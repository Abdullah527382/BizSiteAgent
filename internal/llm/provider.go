package llm

import (
	"context"

	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

type Recommendation struct {
	LeadURL          string   `json:"lead_url"`
	Opportunity      string   `json:"opportunity"`
	AlternativeStack string   `json:"alternative_stack"`
	ValueProposition string   `json:"value_proposition"`
	TalkingPoints    []string `json:"talking_points"`
}

type Provider interface {
	Analyze(context.Context, []model.Lead) ([]Recommendation, error)
}

type Disabled struct{}

func (Disabled) Analyze(context.Context, []model.Lead) ([]Recommendation, error) {
	return nil, nil
}
