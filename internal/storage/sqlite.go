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
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS execution_history (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id TEXT NOT NULL,
		role TEXT NOT NULL,
		content TEXT NOT NULL,
		created_at TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize execution history: %w", err)
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS execution_history_session_idx
		ON execution_history (session_id, id)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("index execution history: %w", err)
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

func (s *Store) SearchLeads(ctx context.Context, query, location string, since time.Time, limit int) ([]model.Lead, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("lead search limit must be from 1 to 100")
	}
	statement := `SELECT name, url, location, category, contact_page,
		phone, technologies, discovered_at, score FROM leads WHERE 1 = 1`
	args := make([]any, 0, 4)
	if query = strings.TrimSpace(query); query != "" {
		statement += ` AND instr(lower(name || ' ' || url || ' ' || category || ' ' || technologies), lower(?)) > 0`
		args = append(args, query)
	}
	if location = strings.TrimSpace(location); location != "" {
		statement += ` AND instr(lower(location), lower(?)) > 0`
		args = append(args, location)
	}
	if !since.IsZero() {
		statement += ` AND discovered_at >= ?`
		args = append(args, since.UTC().Format(time.RFC3339Nano))
	}
	statement += ` ORDER BY score DESC, discovered_at DESC, name ASC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var leads []model.Lead
	for rows.Next() {
		lead, err := scanLead(rows)
		if err != nil {
			return nil, err
		}
		leads = append(leads, lead)
	}
	return leads, rows.Err()
}

func (s *Store) LeadByURL(ctx context.Context, rawURL string) (model.Lead, error) {
	row := s.db.QueryRowContext(ctx, `SELECT name, url, location, category, contact_page,
		phone, technologies, discovered_at, score FROM leads WHERE domain = ?`, domainOf(rawURL))
	lead, err := scanLead(row)
	if err != nil {
		return model.Lead{}, err
	}
	return lead, nil
}

type HistoryMessage struct {
	Role      string
	Content   string
	CreatedAt time.Time
}

func (s *Store) AppendHistory(ctx context.Context, sessionID, role, content string) error {
	if sessionID == "" || role == "" {
		return fmt.Errorf("session ID and message role are required")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO execution_history (session_id, role, content, created_at)
		VALUES (?, ?, ?, ?)`, sessionID, role, content, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func (s *Store) History(ctx context.Context, sessionID string, limit int) ([]HistoryMessage, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("history limit must be from 1 to 100")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT role, content, created_at FROM (
		SELECT role, content, created_at, id FROM execution_history
		WHERE session_id = ? ORDER BY id DESC LIMIT ?
	) ORDER BY id`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var messages []HistoryMessage
	for rows.Next() {
		var message HistoryMessage
		var created string
		if err := rows.Scan(&message.Role, &message.Content, &created); err != nil {
			return nil, err
		}
		message.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, fmt.Errorf("parse history timestamp: %w", err)
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

type scanner interface {
	Scan(...any) error
}

func scanLead(row scanner) (model.Lead, error) {
	var lead model.Lead
	var technologies, discovered string
	if err := row.Scan(&lead.Name, &lead.URL, &lead.Location, &lead.Category, &lead.ContactPage,
		&lead.Phone, &technologies, &discovered, &lead.Score); err != nil {
		return model.Lead{}, err
	}
	if err := json.Unmarshal([]byte(technologies), &lead.Technologies); err != nil {
		return model.Lead{}, fmt.Errorf("decode technologies for %s: %w", lead.URL, err)
	}
	var err error
	lead.DiscoveredAt, err = time.Parse(time.RFC3339Nano, discovered)
	if err != nil {
		return model.Lead{}, fmt.Errorf("parse discovery time for %s: %w", lead.URL, err)
	}
	return lead, nil
}

func domainOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	return strings.TrimPrefix(host, "www.")
}
