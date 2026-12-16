// Package sync contains store sync and import logic for NISABA.
package sync

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"nisaba/db"
)

// ImportResult summarizes one store import run.
type ImportResult struct {
	Store   string
	Added   int
	Skipped int
	Errors  []string
}

// HeroicImportResult summarizes one Heroic library import.
type HeroicImportResult struct {
	Added   int
	Updated int
	Skipped int
	Errors  []string
}

type heroicLibraryEntry struct {
	Store         string `json:"store"`
	Title         string `json:"title"`
	StoreID       string `json:"store_id"`
	Developer     string `json:"developer"`
	IsDLC         bool   `json:"is_dlc"`
	IsMacNative   bool   `json:"is_mac_native"`
	IsLinuxNative bool   `json:"is_linux_native"`
	StoreURL      string `json:"store_url"`
}

// ImportHeroicLibrary imports the flat JSON export produced by
// scripts/export_heroic_library.py. GOG entries are skipped because the daily
// server-side GOG sync owns that store. Epic Games, Amazon Games, Steam,
// itch.io and Humble Bundle entries are imported.
func ImportHeroicLibrary(store *db.Store, data []byte) (HeroicImportResult, error) {
	var result HeroicImportResult

	var entries []heroicLibraryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return result, fmt.Errorf("parse Heroic JSON: %w", err)
	}

	for _, g := range entries {
		storeKey := heroicStoreKey(g.Store)
		if storeKey == "" || storeKey == "gog" {
			result.Skipped++
			continue
		}
		title := strings.TrimSpace(g.Title)
		storeID := strings.TrimSpace(g.StoreID)
		if title == "" || storeID == "" {
			result.Skipped++
			continue
		}

		gameID, err := store.FindGameByStoreID(storeKey, storeID)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", title, err))
			continue
		}
		// DLC entries are matched only by store ID so they are not folded into
		// a full game with the same title.
		if gameID == "" && !g.IsDLC {
			gameID, err = store.FindGameByTitle(title)
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", title, err))
				continue
			}
		}

		added := false
		if gameID == "" {
			gameID = uuid.New().String()
			if err := store.InsertGame(db.InsertGameParams{
				ID:          gameID,
				Title:       title,
				SortTitle:   makeSortTitle(title),
				Developer:   nullableString(strings.TrimSpace(g.Developer)),
				ArtworkJSON: "{}",
				Windows:     true,
				Mac:         g.IsMacNative,
				Linux:       g.IsLinuxNative,
				IsDLC:       g.IsDLC,
			}); err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("%s: insert: %v", title, err))
				continue
			}
			added = true
		}

		if err := store.UpsertGameStoreLink(gameID, storeKey, storeID, strings.TrimSpace(g.StoreURL)); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: store link: %v", title, err))
		}
		if added {
			result.Added++
		} else {
			result.Updated++
		}
	}

	return result, nil
}

func heroicStoreKey(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "epic games", "epic", "epic game store":
		return "epic"
	case "gog", "gog.com":
		return "gog"
	case "amazon games", "amazon":
		return "amazon"
	case "steam":
		return "steam"
	case "itch.io", "itch", "itchio":
		return "itch"
	case "humble bundle", "humble-bundle", "humble":
		return "humble"
	default:
		return ""
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

type artworkJSON struct {
	Cover      artRef `json:"cover"`
	Square     artRef `json:"square"`
	Background artRef `json:"background"`
	Logo       artRef `json:"logo"`
	Icon       artRef `json:"icon"`
}

type artRef struct {
	URL    string `json:"url"`
	Source string `json:"source"`
}

func buildArtwork(cover, square, background, logo, icon, source string) artworkJSON {
	ref := func(url string) artRef {
		if url == "" {
			return artRef{}
		}
		return artRef{URL: url, Source: source}
	}
	return artworkJSON{
		Cover:      ref(cover),
		Square:     ref(square),
		Background: ref(background),
		Logo:       ref(logo),
		Icon:       ref(icon),
	}
}

// makeSortTitle strips leading articles for alphabetical sorting.
func makeSortTitle(title string) string {
	lower := strings.ToLower(title)
	for _, prefix := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(title[len(prefix):])
		}
	}
	return title
}

// nullableString returns nil if s is empty, otherwise &s.
func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
