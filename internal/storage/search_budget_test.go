package storage

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSearchBudgetPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := store.NewSearchBudget(2)
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.Consume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	budget, err = store.NewSearchBudget(2)
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.Consume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := budget.Consume(context.Background()); err == nil {
		t.Fatal("expected daily budget exhaustion")
	}
}
