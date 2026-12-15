package model

import "time"

type Technology struct {
	Name       string    `json:"name"`
	Confidence string    `json:"confidence"`
	Evidence   string    `json:"evidence"`
	SourceURL  string    `json:"source_url,omitempty"`
	ObservedAt time.Time `json:"observed_at,omitzero"`
	Category   string    `json:"category,omitempty"`
}

type Lead struct {
	Name             string       `json:"name"`
	URL              string       `json:"url"`
	Location         string       `json:"location"`
	Category         string       `json:"category"`
	ContactPage      string       `json:"contact_page,omitempty"`
	Phone            string       `json:"phone,omitempty"`
	Technologies     []Technology `json:"technologies"`
	DiscoveredAt     time.Time    `json:"discovered_at"`
	Score            int          `json:"score"`
	ScoreExplanation []string     `json:"-"`
}
