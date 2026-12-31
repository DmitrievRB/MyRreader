package main

import (
	"context"

	"MyRreader/internal/lookup"
	"MyRreader/internal/models"
)

// LookupWord resolves a selected word or short phrase via local SQLite cache and Russian Wikipedia.
func (a *App) LookupWord(word string) (*models.WordLookupResult, error) {
	if a.lookup == nil {
		a.lookup = lookup.NewClient()
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	var store lookup.CacheStore
	if a.repo != nil {
		store = a.repo
	}
	return a.lookup.Lookup(ctx, word, store)
}
