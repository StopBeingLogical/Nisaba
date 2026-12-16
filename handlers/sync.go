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

	base["RecentSyncs"] = recent
	base["SyncStatus"] = h.currentSyncStatus()

	h.render(w, "sync.html", base)
}

// SyncAll runs ownership → wishlist → pricing → enrichment in sequence.
func (h *Handler) SyncAll(w http.ResponseWriter, r *http.Request) {
	h.syncAll.mu.Lock()
	already := h.syncAll.running
	h.syncAll.mu.Unlock()
	if already {
		status := syncStatusData{Running: true, Message: "Full sync already running…"}
		h.renderPartial(w, "sync_status_partial.html", status)
		return
	}

	h.syncAll.mu.Lock()
	h.syncAll.running = true
	h.syncAll.step = "Starting…"
	h.syncAll.lastMsg = ""
	h.syncAll.mu.Unlock()
	h.heroicImport.mu.Lock()
	h.heroicImport.lastMsg = ""
	h.heroicImport.errors = nil
	h.heroicImport.mu.Unlock()

	logID, _ := h.store.StartSync("full")

	go func() {
		setStep := func(s string) {
			h.syncAll.mu.Lock()
			h.syncAll.step = s
			h.syncAll.mu.Unlock()
		}
		finish := func(msg string) {
			h.syncAll.mu.Lock()
			h.syncAll.running = false
			h.syncAll.lastMsg = msg
			h.syncAll.mu.Unlock()
			log.Printf("sync all done: %s", msg)
		}
		finishLog := func(status, errMsg string, added, updated int) {
			if logID > 0 {
				_ = h.store.FinishSync(logID, status, added, updated, errMsg)
			}
		}

		// 1. Ownership
		log.Printf("sync-all: step — Steam ownership")
		setStep("Syncing Steam ownership…")
		ownerResult, err := storesync.SyncSteamOwnership(h.store)
		if err != nil {
			msg := "Full sync failed during ownership: " + err.Error()
			finish(msg)
			finishLog("failed", err.Error(), 0, 0)
			return
		}
		log.Printf("sync-all: ownership done — +%d games, %d errors", ownerResult.Added, len(ownerResult.Errors))
		for _, e := range ownerResult.Errors {
			log.Printf("sync-all ownership: %s", e)
		}

		// 1b. Heroic export file placed in the data directory (optional).
		heroicAdded := 0
		heroicPath := filepath.Join(h.dataDir, "heroic_library.json")
		if data, readErr := os.ReadFile(heroicPath); readErr == nil {
			log.Printf("sync-all: step — Heroic library import (%s)", heroicPath)
			setStep("Importing Heroic library…")
			heroicResult, importErr := storesync.ImportHeroicLibrary(h.store, data)
			if importErr != nil {
				log.Printf("sync-all: Heroic import failed: %v", importErr)
			} else {
				heroicAdded = heroicResult.Added
				log.Printf("sync-all: Heroic import done — +%d games, %d updated, %d skipped, %d errors",
					heroicResult.Added, heroicResult.Updated, heroicResult.Skipped, len(heroicResult.Errors))
				for _, e := range heroicResult.Errors {
					log.Printf("sync-all heroic: %s", e)
				}
			}
		} else if !os.IsNotExist(readErr) {
			log.Printf("sync-all: Heroic import skipped: %v", readErr)
		}

		// 2. Wishlist (Steam is the only wishlist source)
		log.Printf("sync-all: step — Steam wishlist")
		setStep("Syncing Steam wishlist…")
		wlResult, err := storesync.SyncSteamWishlist(h.store)
		if err != nil {
			msg := "Full sync failed during wishlist: " + err.Error()
			finish(msg)
			finishLog("failed", err.Error(), ownerResult.Added, 0)
			return
		}
		log.Printf("sync-all: Steam wishlist done — %d entries, %d errors", wlResult.Added, len(wlResult.Errors))
		for _, e := range wlResult.Errors {
			log.Printf("sync-all wishlist: %s", e)
		}

		h.cleanupWishlistLinks()

		// 3. Pricing — ITAD is authoritative for price, storefront and history.
		log.Printf("sync-all: step — ITAD pricing")
		setStep("Fetching ITAD prices…")
		pResult, err := storesync.SyncITADPricing(h.store, func(step string, done, total int) {
			setStep(fmt.Sprintf("Pricing — %s (%d / %d)", step, done, total))
		})
		if err != nil {
			log.Printf("sync-all: ITAD pricing skipped: %v", err)
			pResult = storesync.PricingResult{}
		}
		log.Printf("sync-all: ITAD done — %d updated, %d not found, %d errors", pResult.Updated, pResult.NotFound, len(pResult.Errors))
		for _, e := range pResult.Errors {
			log.Printf("sync-all pricing: %s", e)
		}

		// GG.deals is retained as a comparison source only — it fills its own
		// columns and never writes ITAD's.
		log.Printf("sync-all: step — GG.deals comparison")
		setStep("Fetching GG.deals comparison prices…")
		ggResult, ggErr := storesync.SyncGGDealsPricing(h.store, func(step string, done, total int) {
			setStep(fmt.Sprintf("GG.deals — %s (%d / %d)", step, done, total))
		})
		if ggErr != nil {
			log.Printf("sync-all: GG.deals comparison skipped: %v", ggErr)
		} else {
			log.Printf("sync-all: GG.deals comparison done — %d priced, %d not found, %d errors", ggResult.Updated, ggResult.NotFound, len(ggResult.Errors))
			for _, e := range ggResult.Errors {
				log.Printf("sync-all gg.deals: %s", e)
			}
		}

		log.Printf("sync-all: step — reseller pricing")
		setStep("Scraping reseller prices for non-Steam entries…")
		rResult, _ := storesync.SyncResellerPricing(h.store, func(step string, done, total int) {
			setStep(fmt.Sprintf("Pricing — %s (%d / %d)", step, done, total))
		})
		log.Printf("sync-all: resellers done — %d updated, %d not found, %d errors", rResult.Updated, rResult.NotFound, len(rResult.Errors))
		for _, e := range rResult.Errors {
			log.Printf("sync-all reseller: %s", e)
		}

		// 4. Enrichment (only if IGDB is configured)
		h.igdbMu.Lock()
		if h.igdb == nil {
			clientID, _ := h.store.GetConfig("igdb.client_id")
			clientSecret, _ := h.store.GetConfig("igdb.client_secret")
			if clientID != "" && clientSecret != "" {
				h.igdb = storesync.NewIGDBClient(clientID, clientSecret)
			}
		}
		client := h.igdb
		h.igdbMu.Unlock()

		enrichNote := ""
		if client != nil {
			log.Printf("sync-all: step — IGDB enrichment")
			setStep("Running IGDB enrichment…")
			h.enrichment.mu.Lock()
			h.enrichment.running = true
			h.enrichment.prog = storesync.EnrichProgress{}
			h.enrichment.mu.Unlock()

			err = storesync.EnrichLibrary(h.store, client, func(p storesync.EnrichProgress) {
				h.enrichment.mu.Lock()
				h.enrichment.prog = p
				h.enrichment.mu.Unlock()
				if p.Done%100 == 0 && p.Done > 0 {
					log.Printf("sync-all: enrichment progress — %d / %d", p.Done, p.Total)
				}
			}, h.rawgClient())

			h.enrichment.mu.Lock()
			h.enrichment.running = false
			p := h.enrichment.prog
			h.enrichment.mu.Unlock()

			if err != nil {
				enrichNote = fmt.Sprintf(", enrichment failed: %v", err)
			} else {
				enrichNote = fmt.Sprintf(", enriched %d/%d", p.Matched, p.Total)
			}

			// EnrichLibrary only reads games, so wishlist entries need their own
			// pass or they stay needs_review with no igdb_id and no artwork.
			log.Printf("sync-all: step — IGDB wishlist enrichment")
			setStep("Running IGDB wishlist enrichment…")
			h.enrichment.mu.Lock()
			h.enrichment.running = true
			h.enrichment.prog = storesync.EnrichProgress{}
			h.enrichment.mu.Unlock()

			wlErr := storesync.EnrichWishlist(h.store, client, func(p storesync.EnrichProgress) {
				h.enrichment.mu.Lock()
				h.enrichment.prog = p
				h.enrichment.mu.Unlock()
				if p.Done%100 == 0 && p.Done > 0 {
					log.Printf("sync-all: wishlist enrichment progress — %d / %d", p.Done, p.Total)
				}
			}, h.rawgClient())

			h.enrichment.mu.Lock()
			h.enrichment.running = false
			wlProg := h.enrichment.prog
			h.enrichment.mu.Unlock()

			if wlErr != nil {
				enrichNote += fmt.Sprintf(", wishlist enrichment failed: %v", wlErr)
			} else {
				enrichNote += fmt.Sprintf(", wishlist enriched %d/%d", wlProg.Matched, wlProg.Total)
			}
		} else {
			enrichNote = ", enrichment skipped (IGDB not configured)"
		}

		summary := fmt.Sprintf(
			"Full sync complete — +%d owned, %d wishlist, %d prices updated%s",
			ownerResult.Added+heroicAdded, wlResult.Added, pResult.Updated, enrichNote,
		)
		finish(summary)
		finishLog("done", "", ownerResult.Added+heroicAdded+wlResult.Added, pResult.Updated)
	}()

	status := syncStatusData{
		Running: true,
		Message: "Full sync started…",
		Detail:  "Ownership → Wishlist → Pricing → Enrichment",
	}
	h.renderPartial(w, "sync_status_partial.html", status)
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
		return syncStatusData{Running: true, Message: "Full sync running…", Detail: syncAllStep}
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

// SyncMysteryPacks analyzes all enabled mystery packs.
func (h *Handler) SyncMysteryPacks(w http.ResponseWriter, r *http.Request) {
	h.mysteryPack.mu.Lock()
	already := h.mysteryPack.running
	h.mysteryPack.mu.Unlock()
	if already {
		h.renderPartial(w, "sync_status_partial.html", syncStatusData{Running: true, Message: "Mystery pack analysis already running…"})
		return
	}

	h.mysteryPack.mu.Lock()
	h.mysteryPack.running = true
	h.mysteryPack.done = 0
	h.mysteryPack.total = 0
	h.mysteryPack.lastMsg = ""
	h.mysteryPack.mu.Unlock()

	logID, _ := h.store.StartSync("mystery_packs")
	go func() {
		apiKey, _ := h.store.GetConfig("ggdeals.api_key")

		result, err := storesync.SyncMysteryPacks(h.store, apiKey, func(done, total int) {
			h.mysteryPack.mu.Lock()
			h.mysteryPack.done = done
			h.mysteryPack.total = total
			h.mysteryPack.mu.Unlock()
		})

		var msg string
		if err != nil {
			msg = "Mystery pack analysis failed: " + err.Error()
		} else {
			var errorSummary string
			if len(result.Errors) > 0 {
				errorSummary = fmt.Sprintf(" (%d errors)", len(result.Errors))
				for _, e := range result.Errors {
					log.Printf("mystery pack: %s", e)
				}
			}
			msg = fmt.Sprintf("Mystery pack analysis complete — %d analyzed%s", result.Analyzed, errorSummary)
		}
		log.Printf("mystery pack sync done: %s", msg)

		if logID > 0 {
			syncStatus := "done"
			errMsg := ""
			if err != nil {
				syncStatus = "failed"
				errMsg = err.Error()
			}
			_ = h.store.FinishSync(logID, syncStatus, result.Analyzed, 0, errMsg)
		}

		h.mysteryPack.mu.Lock()
		h.mysteryPack.running = false
		h.mysteryPack.lastMsg = msg
		h.mysteryPack.mu.Unlock()
	}()

	h.renderPartial(w, "sync_status_partial.html", syncStatusData{
		Running: true,
		Message: "Mystery pack analysis started…",
		Detail:  "Fetching keyshop prices from GG.deals API",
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
