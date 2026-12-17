package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"nisaba/db"
	storesync "nisaba/sync"
)

// syncStatusData is what the sync_status_partial.html template expects.
type syncStatusData struct {
	Running bool
	Message string
	Detail  string
	// PollURL is the endpoint this status fragment polls while a job runs. Empty
	// means the sync dashboard's own /sync/status.
	PollURL      string
	Step         string
	StepDone     int
	StepTotal    int
	StepPct      int
	Progress     string
	LastMessage  string
	LastFinished *time.Time
	Errors       []string
}

// SyncPanel renders the sync dashboard.
func (h *Handler) SyncPanel(w http.ResponseWriter, r *http.Request) {
	base, err := h.baseData("sync")
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}

	recent, _ := h.store.RecentSyncs(20)

	// Last run timestamp per card, keyed by sync_log type.
	lastRuns := map[string]string{}
	for _, kind := range []string{"full", "ownership", "wishlist", "enrichment", "pricing", "collections"} {
		if last, err := h.store.LatestSyncByType(kind); err == nil && last != nil {
			lastRuns[kind] = last.StartedAt
		}
	}

	base["RecentSyncs"] = recent
	base["LastRuns"] = lastRuns
	base["SyncStatus"] = h.currentSyncStatus()

	h.render(w, "sync.html", base)
}

// syncJob describes one background sync run started from the sync page.
type syncJob struct {
	kind        string // sync_log type
	label       string // shown in the status panel
	startDetail string
	logPrefix   string
	run         func(setStep func(string)) (summary string, added, updated int, status, errMsg string)
}

// launchSync starts a background job and guards against overlapping runs.
func (h *Handler) launchSync(w http.ResponseWriter, job syncJob) {
	h.syncAll.mu.Lock()
	if h.syncAll.running {
		running := h.syncAll.label
		h.syncAll.mu.Unlock()
		if running == "" {
			running = "Sync"
		}
		h.renderPartial(w, "sync_status_partial.html", syncStatusData{
			Running: true,
			Message: running + " already running…",
		})
		return
	}
	h.syncAll.running = true
	h.syncAll.label = job.label
	h.syncAll.step = "Starting…"
	h.syncAll.lastMsg = ""
	h.syncAll.mu.Unlock()

	h.heroicImport.mu.Lock()
	h.heroicImport.lastMsg = ""
	h.heroicImport.errors = nil
	h.heroicImport.mu.Unlock()

	logID, _ := h.store.StartSync(job.kind)

	go func() {
		setStep := func(s string) {
			h.syncAll.mu.Lock()
			h.syncAll.step = s
			h.syncAll.mu.Unlock()
		}
		summary, added, updated, status, errMsg := job.run(setStep)
		if logID > 0 {
			_ = h.store.FinishSync(logID, status, added, updated, errMsg)
		}
		h.syncAll.mu.Lock()
		h.syncAll.running = false
		h.syncAll.label = ""
		h.syncAll.lastMsg = summary
		h.syncAll.mu.Unlock()
		if job.logPrefix != "" {
			log.Printf("%s done: %s", job.logPrefix, summary)
		} else {
			log.Printf("%s: %s", job.label, summary)
		}
	}()

	h.renderPartial(w, "sync_status_partial.html", syncStatusData{
		Running: true,
		Message: job.label + " started…",
		Detail:  job.startDetail,
	})
}

// SyncAll runs ownership → wishlist → pricing → enrichment in sequence.
func (h *Handler) SyncAll(w http.ResponseWriter, r *http.Request) {
	h.launchSync(w, syncJob{
		kind:        "full",
		label:       "Full sync",
		startDetail: "Ownership → Wishlist → Pricing → Enrichment",
		logPrefix:   "sync all",
		run:         h.runFullSync,
	})
}

// SyncOwnershipOnly refreshes Steam ownership and imports the optional Heroic
// export file from the data directory.
func (h *Handler) SyncOwnershipOnly(w http.ResponseWriter, r *http.Request) {
	h.launchSync(w, syncJob{
		kind:        "ownership",
		label:       "Ownership sync",
		startDetail: "Steam ownership → Heroic export",
		logPrefix:   "ownership",
		run:         h.runOwnershipSync,
	})
}

// SyncWishlistOnly refreshes the Steam wishlist and runs the link cleanup.
func (h *Handler) SyncWishlistOnly(w http.ResponseWriter, r *http.Request) {
	h.launchSync(w, syncJob{
		kind:        "wishlist",
		label:       "Wishlist sync",
		startDetail: "Steam wishlist → link cleanup",
		logPrefix:   "wishlist",
		run:         h.runWishlistSync,
	})
}

// SyncEnrichmentOnly runs IGDB library and wishlist enrichment.
func (h *Handler) SyncEnrichmentOnly(w http.ResponseWriter, r *http.Request) {
	h.launchSync(w, syncJob{
		kind:        "enrichment",
		label:       "Enrichment",
		startDetail: "IGDB library → wishlist",
		logPrefix:   "enrichment",
		run:         h.runEnrichmentSync,
	})
}

// SyncPricingOnly runs the ITAD on-sale check for wishlist entries.
func (h *Handler) SyncPricingOnly(w http.ResponseWriter, r *http.Request) {
	h.launchSync(w, syncJob{
		kind:        "pricing",
		label:       "Pricing sync",
		startDetail: "ITAD on-sale check",
		logPrefix:   "pricing",
		run:         h.runPricingSync,
	})
}

// syncOwnershipStep syncs Steam ownership, then imports heroic_library.json from
// the data directory when present. heroicAdded is the number of games the
// optional Heroic import added.
func (h *Handler) syncOwnershipStep(scope string, setStep func(string)) (storesync.ImportResult, int, error) {
	log.Printf("%s: step — Steam ownership", scope)
	setStep("Syncing Steam ownership…")
	ownerResult, err := storesync.SyncSteamOwnership(h.store)
	if err != nil {
		return ownerResult, 0, err
	}
	log.Printf("%s: ownership done — +%d games, %d errors", scope, ownerResult.Added, len(ownerResult.Errors))
	for _, e := range ownerResult.Errors {
		log.Printf("%s ownership: %s", scope, e)
	}

	// Heroic export file placed in the data directory (optional).
	heroicAdded := 0
	heroicPath := filepath.Join(h.dataDir, "heroic_library.json")
	if data, readErr := os.ReadFile(heroicPath); readErr == nil {
		log.Printf("%s: step — Heroic library import (%s)", scope, heroicPath)
		setStep("Importing Heroic library…")
		heroicResult, importErr := storesync.ImportHeroicLibrary(h.store, data)
		if importErr != nil {
			log.Printf("%s: Heroic import failed: %v", scope, importErr)
		} else {
			heroicAdded = heroicResult.Added
			log.Printf("%s: Heroic import done — +%d games, %d updated, %d skipped, %d errors",
				scope, heroicResult.Added, heroicResult.Updated, heroicResult.Skipped, len(heroicResult.Errors))
			for _, e := range heroicResult.Errors {
				log.Printf("%s heroic: %s", scope, e)
			}
		}
	} else if !os.IsNotExist(readErr) {
		log.Printf("%s: Heroic import skipped: %v", scope, readErr)
	}

	// Steam collections export placed in the data directory (optional).
	collectionsPath := filepath.Join(h.dataDir, "steam_collections.json")
	if data, readErr := os.ReadFile(collectionsPath); readErr == nil {
		log.Printf("%s: step — Steam collections import (%s)", scope, collectionsPath)
		setStep("Importing Steam collections…")
		scResult, importErr := storesync.ImportSteamCollections(h.store, data)
		if importErr != nil {
			log.Printf("%s: Steam collections import failed: %v", scope, importErr)
		} else {
			log.Printf("%s: Steam collections import done — %d collections, %d games, %d unmatched",
				scope, scResult.Collections, scResult.Games, scResult.Unmatched)
			for _, e := range scResult.Errors {
				log.Printf("%s steam collections: %s", scope, e)
			}
		}
	} else if !os.IsNotExist(readErr) {
		log.Printf("%s: Steam collections import skipped: %v", scope, readErr)
	}

	return ownerResult, heroicAdded, nil
}

// syncWishlistStep refreshes the Steam wishlist and links owned entries.
// scope prefixes the log lines so full and standalone runs are distinguishable.
func (h *Handler) syncWishlistStep(scope string, setStep func(string)) (storesync.WishlistResult, error) {
	log.Printf("%s: step — Steam wishlist", scope)
	setStep("Syncing Steam wishlist…")
	wlResult, err := storesync.SyncSteamWishlist(h.store)
	if err != nil {
		return wlResult, err
	}
	log.Printf("%s: Steam wishlist done — %d entries, %d errors", scope, wlResult.Added, len(wlResult.Errors))
	for _, e := range wlResult.Errors {
		log.Printf("%s wishlist: %s", scope, e)
	}
	h.cleanupWishlistLinks()
	return wlResult, nil
}

// syncPricingStep checks ITAD sale status for the wishlist.
func (h *Handler) syncPricingStep(scope string, setStep func(string)) (storesync.PricingResult, error) {
	log.Printf("%s: step — ITAD on-sale check", scope)
	setStep("Checking ITAD sale status…")
	pResult, err := storesync.SyncITADPricing(h.store, func(step string, done, total int) {
		setStep(fmt.Sprintf("Pricing — %s (%d / %d)", step, done, total))
	})
	if err != nil {
		if scope == "sync-all" {
			log.Printf("%s: ITAD pricing skipped: %v", scope, err)
		} else {
			log.Printf("%s: ITAD pricing failed: %v", scope, err)
		}
		return pResult, err
	}
	log.Printf("%s: ITAD done — %d checked, %d not found, %d errors", scope, pResult.Updated, pResult.NotFound, len(pResult.Errors))
	for _, e := range pResult.Errors {
		log.Printf("%s pricing: %s", scope, e)
	}
	return pResult, nil
}

// syncEnrichmentStep runs IGDB enrichment for the library, then the wishlist.
// configured is false when IGDB credentials are missing.
func (h *Handler) syncEnrichmentStep(scope string, setStep func(string)) (lib, wl storesync.EnrichProgress, libErr, wlErr error, configured bool) {
	client := h.igdbClient()
	if client == nil {
		return lib, wl, nil, nil, false
	}

	log.Printf("%s: step — IGDB enrichment", scope)
	setStep("Running IGDB enrichment…")
	h.enrichment.mu.Lock()
	h.enrichment.running = true
	h.enrichment.prog = storesync.EnrichProgress{}
	h.enrichment.mu.Unlock()

	libErr = storesync.EnrichLibrary(h.store, client, func(p storesync.EnrichProgress) {
		h.enrichment.mu.Lock()
		h.enrichment.prog = p
		h.enrichment.mu.Unlock()
		if p.Total > 0 {
			setStep(fmt.Sprintf("Enriching library — %d / %d", p.Done, p.Total))
		}
		if p.Done%100 == 0 && p.Done > 0 {
			log.Printf("%s: enrichment progress — %d / %d", scope, p.Done, p.Total)
		}
	}, h.rawgClient())

	h.enrichment.mu.Lock()
	lib = h.enrichment.prog
	h.enrichment.running = false
	h.enrichment.mu.Unlock()

	// EnrichLibrary only reads games, so wishlist entries need their own pass.
	log.Printf("%s: step — IGDB wishlist enrichment", scope)
	setStep("Running IGDB wishlist enrichment…")
	h.enrichment.mu.Lock()
	h.enrichment.running = true
	h.enrichment.prog = storesync.EnrichProgress{}
	h.enrichment.mu.Unlock()

	wlErr = storesync.EnrichWishlist(h.store, client, func(p storesync.EnrichProgress) {
		h.enrichment.mu.Lock()
		h.enrichment.prog = p
		h.enrichment.mu.Unlock()
		if p.Total > 0 {
			setStep(fmt.Sprintf("Enriching wishlist — %d / %d", p.Done, p.Total))
		}
		if p.Done%100 == 0 && p.Done > 0 {
			log.Printf("%s: wishlist enrichment progress — %d / %d", scope, p.Done, p.Total)
		}
	}, h.rawgClient())

	h.enrichment.mu.Lock()
	wl = h.enrichment.prog
	h.enrichment.running = false
	h.enrichment.mu.Unlock()

	return lib, wl, libErr, wlErr, true
}

// runOwnershipSync runs only Steam ownership plus the optional Heroic export.
func (h *Handler) runOwnershipSync(setStep func(string)) (string, int, int, string, string) {
	log.Printf("sync-ownership: starting")
	ownerResult, heroicAdded, err := h.syncOwnershipStep("sync-ownership", setStep)
	if err != nil {
		log.Printf("sync-ownership error: %v", err)
		return "Ownership sync failed — " + err.Error(), 0, 0, "failed", err.Error()
	}
	status := "done"
	errMsg := ""
	if len(ownerResult.Errors) > 0 {
		status = "partial"
		errMsg = fmt.Sprintf("%d errors encountered", len(ownerResult.Errors))
	}
	summary := fmt.Sprintf("Ownership sync complete — +%d Steam, +%d Heroic, %d errors",
		ownerResult.Added, heroicAdded, len(ownerResult.Errors))
	return summary, ownerResult.Added + heroicAdded, 0, status, errMsg
}

// runFullSync is the complete pipeline: ownership → wishlist → pricing → enrichment.
func (h *Handler) runFullSync(setStep func(string)) (string, int, int, string, string) {
	// 1. Ownership
	ownerResult, heroicAdded, err := h.syncOwnershipStep("sync-all", setStep)
	if err != nil {
		msg := "Full sync failed during ownership: " + err.Error()
		return msg, 0, 0, "failed", err.Error()
	}
	// 2. Wishlist (Steam is the only wishlist source)
	wlResult, err := h.syncWishlistStep("sync-all", setStep)
	if err != nil {
		msg := "Full sync failed during wishlist: " + err.Error()
		return msg, ownerResult.Added + heroicAdded, 0, "failed", err.Error()
	}

	// 3. Pricing — ITAD only, reduced to an on-sale boolean check.
	pResult, err := h.syncPricingStep("sync-all", setStep)
	if err != nil {
		pResult = storesync.PricingResult{}
	}

	// 4. Enrichment (only if IGDB is configured)
	lib, wl, libErr, wlErr, configured := h.syncEnrichmentStep("sync-all", setStep)
	enrichNote := ""
	if configured {
		if libErr != nil {
			enrichNote = fmt.Sprintf(", enrichment failed: %v", libErr)
		} else {
			enrichNote = fmt.Sprintf(", enriched %d/%d", lib.Matched, lib.Total)
		}
		if wlErr != nil {
			enrichNote += fmt.Sprintf(", wishlist enrichment failed: %v", wlErr)
		} else {
			enrichNote += fmt.Sprintf(", wishlist enriched %d/%d", wl.Matched, wl.Total)
		}
	} else {
		enrichNote = ", enrichment skipped (IGDB not configured)"
	}

	summary := fmt.Sprintf(
		"Full sync complete — +%d owned, %d wishlist, %d priced checked%s",
		ownerResult.Added+heroicAdded, wlResult.Added, pResult.Updated, enrichNote,
	)
	return summary, ownerResult.Added + heroicAdded + wlResult.Added, pResult.Updated, "done", ""
}

// runWishlistSync runs only the Steam wishlist refresh and link cleanup.
func (h *Handler) runWishlistSync(setStep func(string)) (string, int, int, string, string) {
	log.Printf("sync-wishlist: starting")
	result, err := h.syncWishlistStep("sync-wishlist", setStep)
	if err != nil {
		log.Printf("sync-wishlist error: %v", err)
		return "Wishlist sync failed — " + err.Error(), 0, 0, "failed", err.Error()
	}
	status := "done"
	errMsg := ""
	if len(result.Errors) > 0 {
		status = "partial"
		errMsg = fmt.Sprintf("%d errors encountered", len(result.Errors))
	}
	summary := fmt.Sprintf("Wishlist sync complete — %d entries, %d removed, %d errors", result.Added, result.Removed, len(result.Errors))
	return summary, result.Added, 0, status, errMsg
}

// runEnrichmentSync runs only IGDB library and wishlist enrichment.
func (h *Handler) runEnrichmentSync(setStep func(string)) (string, int, int, string, string) {
	log.Printf("sync-enrichment: starting")
	lib, wl, libErr, wlErr, configured := h.syncEnrichmentStep("sync-enrichment", setStep)
	if !configured {
		return "Enrichment skipped — IGDB is not configured", 0, 0, "failed", "IGDB credentials not configured"
	}
	var errParts []string
	if libErr != nil {
		log.Printf("sync-enrichment error: library: %v", libErr)
		errParts = append(errParts, "library: "+libErr.Error())
	}
	if wlErr != nil {
		log.Printf("sync-enrichment error: wishlist: %v", wlErr)
		errParts = append(errParts, "wishlist: "+wlErr.Error())
	}
	status := "done"
	if len(errParts) > 0 {
		if libErr != nil && wlErr != nil {
			status = "failed"
		} else {
			status = "partial"
		}
	}
	summary := fmt.Sprintf("Enrichment complete — library %d/%d, wishlist %d/%d", lib.Matched, lib.Total, wl.Matched, wl.Total)
	if len(errParts) > 0 {
		summary = fmt.Sprintf("Enrichment finished with errors — library %d/%d, wishlist %d/%d (%s)",
			lib.Matched, lib.Total, wl.Matched, wl.Total, strings.Join(errParts, "; "))
	}
	return summary, 0, lib.Matched + wl.Matched, status, strings.Join(errParts, "; ")
}

// runPricingSync runs only the ITAD on-sale check.
func (h *Handler) runPricingSync(setStep func(string)) (string, int, int, string, string) {
	log.Printf("sync-pricing: starting")
	result, err := h.syncPricingStep("sync-pricing", setStep)
	if err != nil {
		log.Printf("sync-pricing error: %v", err)
		return "Pricing sync failed — " + err.Error(), 0, 0, "failed", err.Error()
	}
	status := "done"
	errMsg := ""
	if len(result.Errors) > 0 {
		status = "partial"
		errMsg = fmt.Sprintf("%d errors encountered", len(result.Errors))
	}
	summary := fmt.Sprintf("Pricing sync complete — %d checked, %d not found, %d errors", result.Updated, result.NotFound, len(result.Errors))
	return summary, 0, result.Updated, status, errMsg
}

// SyncInstallState accepts a JSON payload from the browser File System Access
// API client and records install state for the identified device.
func (h *Handler) SyncInstallState(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceName string            `json:"device_name"`
		Platform   string            `json:"platform"`
		Games      []db.InstallInput `json:"games"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if req.DeviceName == "" {
		http.Error(w, "device_name required", http.StatusBadRequest)
		return
	}

	devID := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(req.DeviceName), " ", "-"))

	logID, _ := h.store.StartSync("install")
	installed, notFound, err := h.store.SyncInstallSources(devID, req.DeviceName, req.Platform, req.Games)
	if logID > 0 {
		if err != nil {
			_ = h.store.FinishSync(logID, "failed", 0, 0, err.Error())
		} else {
			_ = h.store.FinishSync(logID, "done", installed, 0, "")
		}
	}
	if err != nil {
		log.Printf("sync install: %v", err)
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}

	log.Printf("install sync: %d installed, %d not found (device=%s)", installed, notFound, devID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"installed": installed,
		"not_found": notFound,
	})
}

// SyncPlaynite accepts a JSON payload from a Playnite script and records
// game metadata and ownership.
func (h *Handler) SyncPlaynite(w http.ResponseWriter, r *http.Request) {
	secret, _ := h.store.GetConfig("sync.api_secret")
	if secret != "" {
		provided := r.Header.Get("X-Nisaba-Secret")
		if provided != secret {
			http.Error(w, "invalid secret", http.StatusUnauthorized)
			return
		}
	} else if !h.validSession(r) {
		http.Error(w, "auth required", http.StatusUnauthorized)
		return
	}

	var req struct {
		Games []struct {
			ID               string `json:"id"`
			Title            string `json:"title"`
			Source           string `json:"source"`
			StoreID          string `json:"store_id"`
			StoreURL         string `json:"store_url"`
			PlayTimeMinutes  int    `json:"play_time_minutes"`
			LastPlayed       string `json:"last_played"`
			Windows          bool   `json:"windows"`
			Mac              bool   `json:"mac"`
			Linux            bool   `json:"linux"`
			Developer        string `json:"developer"`
			Publisher        string `json:"publisher"`
			ReleaseDate      string `json:"release_date"`
			Description      string `json:"description"`
			ShortDescription string `json:"short_description"`
		} `json:"games"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("SyncPlaynite: JSON decode error: %v", err)
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	log.Printf("SyncPlaynite: received %d games", len(req.Games))
	logID, _ := h.store.StartSync("ownership")
	var added, updated int
	var errors []string

	for _, g := range req.Games {
		gameID, err := h.store.FindGameByStoreID(g.Source, g.StoreID)
		if err != nil {
			log.Printf("SyncPlaynite: db error searching for %s: %v", g.Title, err)
			errors = append(errors, fmt.Sprintf("%s: db error searching: %v", g.Title, err))
			continue
		}

		if gameID == "" {
			gameID, err = h.store.FindGameByTitle(g.Title)
			if err != nil {
				log.Printf("SyncPlaynite: db error searching by title for %s: %v", g.Title, err)
			}
			if gameID != "" {
				log.Printf("SyncPlaynite: matched %s by title (no store link found)", g.Title)
			}
		}

		if gameID == "" {
			gameID = uuid.New().String()
			err = h.store.InsertGame(db.InsertGameParams{
				ID:               gameID,
				Title:            g.Title,
				SortTitle:        makeSortTitleH(g.Title),
				Developer:        &g.Developer,
				Description:      &g.Description,
				ShortDescription: &g.ShortDescription,
				ReleaseDate:      &g.ReleaseDate,
				Windows:          g.Windows,
				Mac:              g.Mac,
				Linux:            g.Linux,
				ArtworkJSON:      "{}",
			})
			if err != nil {
				errors = append(errors, fmt.Sprintf("%s: failed to insert: %v", g.Title, err))
				continue
			}
			added++
		} else {
			updated++
		}

		_ = h.store.UpsertGameStoreLink(gameID, g.Source, g.StoreID, g.StoreURL)

		if g.PlayTimeMinutes > 0 {
			_ = h.store.UpdatePlayTimeIfGreater(gameID, g.PlayTimeMinutes)
		}
		if g.LastPlayed != "" {
			if t, err := time.Parse(time.RFC3339, g.LastPlayed); err == nil {
				_ = h.store.UpdateLastPlayedIfLater(gameID, t)
			}
		}
	}

	if logID > 0 {
		status := "done"
		errMsg := ""
		if len(errors) > 0 {
			status = "partial"
			errMsg = fmt.Sprintf("%d errors encountered", len(errors))
			runID := time.Now().Format(time.RFC3339)
			_ = h.store.AppendSyncErrors("ownership", runID, errors)
		}
		_ = h.store.FinishSync(logID, status, added, updated, errMsg)
	}

	h.cleanupWishlistLinks()

	log.Printf("SyncPlaynite: finished. added=%d, updated=%d, errors=%d", added, updated, len(errors))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"added":   added,
		"updated": updated,
		"errors":  len(errors),
	})
}

// currentSyncStatus snapshots all running-state flags into a syncStatusData.
func (h *Handler) currentSyncStatus() syncStatusData {
	h.syncAll.mu.Lock()
	syncAllRunning := h.syncAll.running
	syncAllLabel := h.syncAll.label
	syncAllStep := h.syncAll.step
	syncAllMsg := h.syncAll.lastMsg
	h.syncAll.mu.Unlock()

	h.enrichment.mu.Lock()
	enrichRunning := h.enrichment.running
	prog := h.enrichment.prog
	enrichMsg := h.enrichment.lastMsg
	h.enrichment.mu.Unlock()

	h.heroicImport.mu.Lock()
	heroicRunning := h.heroicImport.running
	heroicMsg := h.heroicImport.lastMsg
	heroicErrors := append([]string(nil), h.heroicImport.errors...)
	h.heroicImport.mu.Unlock()

	switch {
	case syncAllRunning:
		if syncAllLabel == "" {
			syncAllLabel = "Sync"
		}
		return syncStatusData{Running: true, Message: syncAllLabel + " running…", Detail: syncAllStep}
	case enrichRunning:
		return syncStatusData{
			Running:  true,
			Message:  "Running IGDB enrichment…",
			Progress: fmt.Sprintf("%d / %d matched (%d errors)", prog.Matched, prog.Total, prog.Errors),
			Detail:   fmt.Sprintf("%d games processed", prog.Done),
		}
	case heroicRunning:
		return syncStatusData{
			Running: true,
			Message: "Importing Heroic library…",
			Detail:  "Updating ownership from uploaded Heroic export",
		}
	case heroicMsg != "":
		return syncStatusData{Running: false, LastMessage: heroicMsg, Errors: heroicErrors}
	case syncAllMsg != "":
		return syncStatusData{Running: false, LastMessage: syncAllMsg}
	default:
		return syncStatusData{Running: false, LastMessage: enrichMsg}
	}
}

// SyncStatus returns an HTMX fragment with current sync progress.
func (h *Handler) SyncStatus(w http.ResponseWriter, r *http.Request) {
	h.renderPartial(w, "sync_status_partial.html", h.currentSyncStatus())
}

// rawgClient lazily loads the RAWG client from config, returning nil if not configured.
func (h *Handler) rawgClient() *storesync.RAWGClient {
	h.rawgMu.Lock()
	defer h.rawgMu.Unlock()
	if h.rawg == nil {
		key, _ := h.store.GetConfig("rawg.api_key")
		if key != "" {
			h.rawg = storesync.NewRAWGClient(key)
		}
	}
	return h.rawg
}

// ImportSteamCollections accepts an uploaded export from
// scripts/export_steam_collections.py and replaces the read-only Steam
// collections in Nisaba.
func (h *Handler) ImportSteamCollections(w http.ResponseWriter, r *http.Request) {
	fail := func(msg string) {
		h.renderPartial(w, "sync_status_partial.html", syncStatusData{Running: false, LastMessage: msg})
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		fail("Steam collections import failed: " + err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail("Steam collections import failed: " + err.Error())
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		fail("Steam collections import failed: " + err.Error())
		return
	}

	logID, _ := h.store.StartSync("collections")
	result, err := storesync.ImportSteamCollections(h.store, data)
	if err != nil {
		if logID > 0 {
			_ = h.store.FinishSync(logID, "failed", 0, 0, err.Error())
		}
		log.Printf("steam collections import failed: %v", err)
		fail("Steam collections import failed: " + err.Error())
		return
	}
	status := "done"
	errMsg := ""
	if len(result.Errors) > 0 {
		status = "partial"
		errMsg = fmt.Sprintf("%d errors encountered", len(result.Errors))
		_ = h.store.AppendSyncErrors("collections", time.Now().Format(time.RFC3339), result.Errors)
	}
	if logID > 0 {
		_ = h.store.FinishSync(logID, status, 0, result.Games, errMsg)
	}
	msg := fmt.Sprintf("Steam collections imported — %d collections, %d games linked", result.Collections, result.Games)
	if result.Unmatched > 0 {
		msg += fmt.Sprintf(", %d unmatched apps", result.Unmatched)
	}
	if len(result.Errors) > 0 {
		msg += fmt.Sprintf(" (%d errors)", len(result.Errors))
	}
	log.Printf("steam collections import: %s", msg)
	h.renderPartial(w, "sync_status_partial.html", syncStatusData{
		Running:     false,
		LastMessage: msg,
		Errors:      result.Errors,
	})
}

// ImportHeroic accepts an uploaded Heroic library JSON export and imports
// Epic Games, Amazon Games, Steam, itch.io and Humble Bundle ownership from
// it (GOG is owned by the server-side sync). The import runs in the background
// so the Sync page shows a running status immediately and polls for completion.
func (h *Handler) ImportHeroic(w http.ResponseWriter, r *http.Request) {
	fail := func(msg string) {
		h.renderPartial(w, "sync_status_partial.html", syncStatusData{Running: false, LastMessage: msg})
	}

	h.heroicImport.mu.Lock()
	already := h.heroicImport.running
	h.heroicImport.mu.Unlock()
	if already {
		h.renderPartial(w, "sync_status_partial.html", syncStatusData{
			Running: true,
			Message: "Heroic import already running…",
		})
		return
	}

	if err := r.ParseMultipartForm(16 << 20); err != nil {
		fail("Heroic import failed: " + err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail("Heroic import failed: " + err.Error())
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		fail("Heroic import failed: " + err.Error())
		return
	}

	h.heroicImport.mu.Lock()
	h.heroicImport.running = true
	h.heroicImport.lastMsg = ""
	h.heroicImport.errors = nil
	h.heroicImport.mu.Unlock()

	logID, _ := h.store.StartSync("ownership")

	go func() {
		finish := func(msg string, errs []string) {
			h.heroicImport.mu.Lock()
			h.heroicImport.running = false
			h.heroicImport.lastMsg = msg
			h.heroicImport.errors = errs
			h.heroicImport.mu.Unlock()
			log.Printf("heroic import: %s", msg)
		}

		result, err := storesync.ImportHeroicLibrary(h.store, data)
		if err != nil {
			if logID > 0 {
				_ = h.store.FinishSync(logID, "failed", 0, 0, err.Error())
			}
			finish("Heroic import failed: "+err.Error(), nil)
			return
		}

		status := "done"
		errMsg := ""
		if len(result.Errors) > 0 {
			status = "partial"
			errMsg = fmt.Sprintf("%d errors encountered", len(result.Errors))
			runID := time.Now().Format(time.RFC3339)
			_ = h.store.AppendSyncErrors("ownership", runID, result.Errors)
		}
		if logID > 0 {
			_ = h.store.FinishSync(logID, status, result.Added, result.Updated, errMsg)
		}
		for _, e := range result.Errors {
			log.Printf("heroic import: %s", e)
		}

		h.cleanupWishlistLinks()
		msg := fmt.Sprintf("Heroic import complete — %d added, %d updated, %d skipped (%d errors)",
			result.Added, result.Updated, result.Skipped, len(result.Errors))
		finish(msg, result.Errors)
	}()

	h.renderPartial(w, "sync_status_partial.html", syncStatusData{
		Running: true,
		Message: "Importing Heroic library…",
		Detail:  "Updating ownership from uploaded Heroic export",
	})
}
