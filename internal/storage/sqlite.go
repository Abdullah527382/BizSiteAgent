package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/model"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	store := &Store{db: db}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS leads (
		domain TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		url TEXT NOT NULL,
		location TEXT NOT NULL,
		category TEXT NOT NULL,
		contact_page TEXT NOT NULL,
		phone TEXT NOT NULL,
		technologies TEXT NOT NULL,
		discovered_at TEXT NOT NULL,
		score INTEGER NOT NULL,
		delivered INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize lead database: %w", err)
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) AddNew(ctx context.Context, leads []model.Lead) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO leads
		(domain, name, url, location, category, contact_page, phone, technologies, discovered_at, score)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, lead := range leads {
		technologies, err := json.Marshal(lead.Technologies)
		if err != nil {
			return fmt.Errorf("encode technologies for %s: %w", lead.URL, err)
		}
		if _, err := stmt.ExecContext(ctx, domainOf(lead.URL), lead.Name, lead.URL, lead.Location,
			lead.Category, lead.ContactPage, lead.Phone, string(technologies),
			lead.DiscoveredAt.UTC().Format(time.RFC3339Nano), lead.Score); err != nil {
			return fmt.Errorf("store lead %s: %w", lead.URL, err)
		}
	}
	return tx.Commit()
}

func (s *Store) Undelivered(ctx context.Context) ([]model.Lead, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, url, location, category, contact_page,
		phone, technologies, discovered_at, score FROM leads WHERE delivered = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var leads []model.Lead
	for rows.Next() {
		var lead model.Lead
		var technologies, discovered string
		if err := rows.Scan(&lead.Name, &lead.URL, &lead.Location, &lead.Category, &lead.ContactPage,
			&lead.Phone, &technologies, &discovered, &lead.Score); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(technologies), &lead.Technologies); err != nil {
			return nil, fmt.Errorf("decode technologies for %s: %w", lead.URL, err)
		}
		lead.DiscoveredAt, err = time.Parse(time.RFC3339Nano, discovered)
		if err != nil {
			return nil, fmt.Errorf("parse discovery time for %s: %w", lead.URL, err)
		}
		leads = append(leads, lead)
	}
	return leads, rows.Err()
}

func (s *Store) MarkDelivered(ctx context.Context, leads []model.Lead) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `UPDATE leads SET delivered = 1 WHERE domain = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, lead := range leads {
		if _, err := stmt.ExecContext(ctx, domainOf(lead.URL)); err != nil {
			return fmt.Errorf("mark lead %s delivered: %w", lead.URL, err)
		}
	}
	return tx.Commit()
}

func domainOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	return strings.TrimPrefix(host, "www.")
}
