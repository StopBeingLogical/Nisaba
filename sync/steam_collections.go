package sync

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"nisaba/db"
)

// SteamCollectionEntry is one collection in the local exporters flat JSON.
type SteamCollectionEntry struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Apps []int64 `json:"apps"`
}

// SteamCollectionsExport is the file produced by scripts/export_steam_collections.py.
type SteamCollectionsExport struct {
	Collections []SteamCollectionEntry `json:"collections"`
}

// CollectionImportResult summarizes one Steam collection import.
type CollectionImportResult struct {
	Collections int
	Games       int
	Unmatched   int
	Skipped     int
	Errors      []string
}

// ImportSteamCollections replaces the Steam-sourced collections with the
// exporter snapshot. Steam collections are read-only in Nisaba; local
// collections are left untouched. Membership is matched to library games by
// owned Steam store id.
func ImportSteamCollections(store *db.Store, data []byte) (CollectionImportResult, error) {
	var result CollectionImportResult
	var export SteamCollectionsExport
	if err := json.Unmarshal(data, &export); err != nil {
		return result, fmt.Errorf("parse Steam collections JSON: %w", err)
	}

	valid := make([]SteamCollectionEntry, 0, len(export.Collections))
	appSet := map[string]bool{}
	var appIDs []string
	for _, c := range export.Collections {
		c.ID = strings.TrimSpace(c.ID)
		c.Name = strings.TrimSpace(c.Name)
		if c.ID == "" || c.Name == "" {
			result.Skipped++
			continue
		}
		valid = append(valid, c)
		for _, app := range c.Apps {
			id := strconv.FormatInt(app, 10)
			if !appSet[id] {
				appSet[id] = true
				appIDs = append(appIDs, id)
			}
		}
	}

	gameIDs, err := store.SteamGameIDsByAppID(appIDs)
	if err != nil {
		return result, fmt.Errorf("match Steam collections: %w", err)
	}

	keepIDs := make([]string, 0, len(valid))
	for _, c := range valid {
		id := "steam:" + c.ID
		if err := store.UpsertSteamCollection(id, c.ID, c.Name); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", c.Name, err))
			continue
		}
		keepIDs = append(keepIDs, id)
		seen := map[string]bool{}
		var members []string
		for _, app := range c.Apps {
			appID := strconv.FormatInt(app, 10)
			gid, ok := gameIDs[appID]
			if !ok {
				result.Unmatched++
				continue
			}
			if !seen[gid] {
				seen[gid] = true
				members = append(members, gid)
			}
		}
		if err := store.SetCollectionGames(id, members); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", c.Name, err))
			continue
		}
		result.Collections++
		result.Games += len(members)
	}

	if err := store.PruneSteamCollections(keepIDs); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("prune stale collections: %v", err))
	}
	return result, nil
}
