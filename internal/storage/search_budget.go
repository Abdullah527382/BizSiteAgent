package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type SearchBudget struct {
	store *Store
	limit int
}

func (s *Store) NewSearchBudget(limit int) (*SearchBudget, error) {
	if limit < 1 {
		return nil, fmt.Errorf("daily search budget must be positive")
	}
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS search_request_budget (
		day TEXT PRIMARY KEY,
		requests INTEGER NOT NULL
	)`); err != nil {
		return nil, fmt.Errorf("initialize search budget: %w", err)
	}
	return &SearchBudget{store: s, limit: limit}, nil
}

func (b *SearchBudget) Consume(ctx context.Context) error {
	var count int
	err := b.store.db.QueryRowContext(ctx, `INSERT INTO search_request_budget (day, requests)
		VALUES (?, 1)
		ON CONFLICT(day) DO UPDATE SET requests = requests + 1
		WHERE requests < ?
		RETURNING requests`, time.Now().UTC().Format("2006-01-02"), b.limit).Scan(&count)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("daily search request budget exhausted")
	}
	if err != nil {
		return fmt.Errorf("reserve search request budget: %w", err)
	}
	return nil
}
