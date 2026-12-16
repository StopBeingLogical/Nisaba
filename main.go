package main

import (
	"database/sql"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	_ "modernc.org/sqlite"

	"nisaba/db"
	"nisaba/handlers"
	storesync "nisaba/sync"
)

//go:embed templates/*
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

//go:embed schema.sql
var schemaSQL string

func main() {
	// ── Flags ─────────────────────────────────────────────────
	setPassword := flag.String("set-password", "", "Hash and store this password, then exit")
	flag.Parse()

	// ── Database ─────────────────────────────────────────────
	dbPath := os.Getenv("NISABA_DB_PATH")
	if dbPath == "" {
		dbPath = "./nisaba.db"
	}

	sqlDB, err := sql.Open("sqlite", dbPath+"?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer sqlDB.Close()
	// SQLite is single-writer; limit to 1 connection to avoid SQLITE_BUSY errors.
	sqlDB.SetMaxOpenConns(1)

	if err := runMigrations(sqlDB); err != nil {
		log.Fatalf("failed to run migrations: %v", err)
	}

	// ── Set-password mode ─────────────────────────────────────
	if *setPassword != "" {
		store := db.New(sqlDB)
		hash, err := handlers.HashPassword(*setPassword)
		if err != nil {
			log.Fatalf("hash password: %v", err)
		}
		if err := store.SetConfig("auth.password_hash", hash); err != nil {
			log.Fatalf("save password: %v", err)
		}
		fmt.Println("Password set successfully.")
		return
	}

	// ── Templates ─────────────────────────────────────────────
	// Sub-FS strips the "templates/" prefix so handlers can refer to files
	// by bare name (e.g. "library.html" not "templates/library.html").
	tmplFS, err := fs.Sub(templateFS, "templates")
	if err != nil {
		log.Fatalf("failed to sub template FS: %v", err)
	}

	// ── Log capture ───────────────────────────────────────────
	dataDir := filepath.Dir(dbPath)
	handlers.InitLogCapture(dataDir)

	// ── Handler dependencies ──────────────────────────────────
	store := db.New(sqlDB)
	if n, err := store.BackfillDLCFlags(); err != nil {
		log.Printf("warn: backfill DLC flags: %v", err)
	} else if n > 0 {
		log.Printf("Backfilled DLC flag on %d games", n)
	}

	// Clear prices from sources that are no longer active.
	if err := store.ClearStalePrices("allkeyshop"); err != nil {
		log.Printf("warn: clearing allkeyshop prices: %v", err)
	}

	// Refresh prices and the GOG library on a daily schedule rather than only
	// on demand. The library has its own window so prices stay price-only.
	storesync.StartDailyPriceSync(store)
	storesync.StartDailyGOGLibrarySync(store)

	h := handlers.New(store, tmplFS, handlers.TemplateFuncMap(), dataDir)

	// ── Router ────────────────────────────────────────────────
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// ── Public routes (no auth required) ─────────────────────
	r.Handle("/static/*", http.FileServerFS(staticFS))
	r.Get("/img/proxy", h.ProxyImage)
	r.Post("/auth/login", h.Login) // modal login form submission
	r.Get("/", h.Dashboard)
	r.Get("/library", h.Library)
	r.Get("/library/search", h.GameSearch)
	r.Get("/library/{id}", h.GameDetail)
	r.Get("/wishlist", h.Wishlist)
	r.Get("/wishlist/{id}", h.WishlistDetail)
	r.Get("/sync/status", h.SyncStatus) // polled by HTMX while syncs run

	// ── Extension scrape API (no auth, raw data only) ─────────
	r.Post("/api/mystery-packs/scrape/queue", h.ScrapeQueue)
	r.Get("/api/mystery-packs/scrape/review", h.ScrapeReview)
	r.Post("/api/mystery-packs/scrape/apply", h.ScrapeApply)
	r.Post("/api/sync/playnite", h.SyncPlaynite)

	// Game lookup route (needs to accept OPTIONS for CORS preflight)
	r.Route("/api/mystery-packs/lookup-game", func(r chi.Router) {
		r.Post("/", h.LookupGameSteamID)
		r.Options("/", h.LookupGameSteamID)
	})

	// ── Protected routes (auth required) ─────────────────────
	r.Group(func(r chi.Router) {
		r.Use(h.AuthMiddleware)

		// Library write operations
		r.Get("/library/export", h.ExportLibrary)
		r.Get("/library/add", h.AddGameForm)
		r.Post("/library/add", h.CreateGame)
		r.Post("/library/{id}/user", h.UpdateUserData)
		r.Post("/library/{id}/rehydrate", h.Rehydrate)

		// Wishlist write operations
		r.Get("/wishlist/search", h.SearchWishlistAdd)
		r.Post("/wishlist/add", h.AddWishlistEntry)
		r.Post("/wishlist/{id}/user", h.UpdateWishlistUserData)
		r.Post("/wishlist/{id}/remove", h.RemoveWishlistEntry)
		r.Post("/wishlist/{id}/purchased", h.PurchasedWishlistEntry)
		r.Post("/wishlist/{id}/flag-remove", h.FlagWishlistRemove)

		// Sync
		r.Get("/sync", h.SyncPanel)
		r.Post("/sync/all", h.SyncAll)
		r.Post("/sync/install", h.SyncInstallState)
		r.Post("/sync/heroic", h.ImportHeroic)

		// Logs
		r.Get("/logs", h.Logs)
		r.Get("/logs/console", h.LogsConsole)

		// Enrichment review queue
		r.Get("/review", h.ReviewQueue)
		r.Get("/review/{id}/search", h.SearchIGDB)
		r.Post("/review/{id}/match", h.SetMatch)
		r.Post("/review/{id}/skip", h.SkipMatch)

		// Candidate match review — side-by-side queues with a persisted verdict
		r.Get("/match-review", h.MatchReview)
		r.Post("/match-review/save", h.MatchReviewSave)
		r.Post("/match-review/find", h.MatchReviewFind)
		r.Get("/match-review/status", h.MatchReviewStatus)
		r.Get("/match-review/{id}/search", h.MatchReviewSearch)
		r.Post("/match-review/{id}/candidate", h.MatchReviewSetCandidate)
		r.Post("/match-review/apply", h.MatchReviewApply)
		r.Get("/match-review/apply/status", h.MatchReviewApplyStatus)

		// GOG token import
		r.Post("/auth/gog/exchange", h.GOGAuthExchange)
		r.Post("/auth/gog/push", h.GOGAuthPush)

		// Mystery packs
		r.Get("/mystery-packs", h.MysteryPacks)
		r.Get("/mystery-packs/{id}", h.MysteryPackDetail)
		r.Post("/mystery-packs/sites/add", h.AddMysteryPackSite)
		r.Post("/mystery-packs/add", h.AddMysteryPack)
		r.Post("/mystery-packs/{id}/games/add", h.AddPackGame)
		r.Post("/mystery-packs/{id}/games/{title}/remove", h.RemovePackGame)
		r.Post("/mystery-packs/{id}/price", h.UpdatePackPrice)
		r.Post("/mystery-packs/{id}/delete", h.DeleteMysteryPack)
		r.Post("/mystery-packs/{id}/analyze", h.AnalyzePack)
		r.Post("/sync/mystery-packs", h.SyncMysteryPacks)

		// Settings
		r.Get("/settings", h.Settings)
		r.Post("/settings", h.SaveSettings)
		r.Post("/settings/thresholds", h.AddPriceThreshold)
		r.Post("/settings/thresholds/{id}/delete", h.DeletePriceThreshold)
		r.Post("/settings/password", h.ChangePassword)

		// Auth
		r.Post("/logout", h.Logout)
	})

	// ── Server ────────────────────────────────────────────────
	port := os.Getenv("NISABA_PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("NISABA running on :%s", port)
	if err := http.ListenAndServe(":"+port, r); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

// runMigrations applies the embedded schema.sql on every startup, then runs
// additive column migrations (ALTER TABLE ADD COLUMN). Duplicate-column errors
// are silently ignored so the migrations are idempotent.
func runMigrations(sqlDB *sql.DB) error {
	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		return err
	}
	additive := []string{
		`ALTER TABLE wishlist_entries ADD COLUMN flag_remove INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE games ADD COLUMN is_dlc INTEGER NOT NULL DEFAULT 0`,
		`CREATE TABLE IF NOT EXISTS price_thresholds (
			id        INTEGER PRIMARY KEY AUTOINCREMENT,
			label     TEXT    NOT NULL,
			max_price REAL    NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sync_errors (
			id        INTEGER PRIMARY KEY AUTOINCREMENT,
			sync_type TEXT    NOT NULL,
			run_id    TEXT    NOT NULL,
			message   TEXT    NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sync_errors_type ON sync_errors (sync_type, id DESC)`,
		`ALTER TABLE wishlist_entries ADD COLUMN best_price_url TEXT`,
		`ALTER TABLE wishlist_entries ADD COLUMN on_sale INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE wishlist_entries ADD COLUMN gg_deals_price REAL`,
		`ALTER TABLE wishlist_entries ADD COLUMN gg_deals_url TEXT`,
		`CREATE TABLE IF NOT EXISTS match_review_rejections (
			game_id     TEXT    NOT NULL REFERENCES games(id) ON DELETE CASCADE,
			igdb_id     INTEGER NOT NULL,
			rejected_at TEXT    NOT NULL DEFAULT (datetime('now')),
			PRIMARY KEY (game_id, igdb_id)
		)`,
		// Evidence columns on the match-review queue (see schema.sql).
		`ALTER TABLE match_review ADD COLUMN summary TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE match_review ADD COLUMN genres TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE match_review ADD COLUMN platforms TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE match_review ADD COLUMN igdb_url TEXT NOT NULL DEFAULT ''`,
		`CREATE TABLE IF NOT EXISTS mystery_pack_sites (
			id       TEXT PRIMARY KEY,
			name     TEXT NOT NULL,
			base_url TEXT NOT NULL,
			enabled  INTEGER NOT NULL DEFAULT 1
		)`,
		`CREATE TABLE IF NOT EXISTS mystery_packs (
			id         TEXT PRIMARY KEY,
			site_id    TEXT NOT NULL REFERENCES mystery_pack_sites(id) ON DELETE CASCADE,
			name       TEXT NOT NULL,
			url        TEXT NOT NULL,
			pack_type  TEXT NOT NULL CHECK (pack_type IN ('set_list','min_value')),
			price_usd  REAL,
			key_count  INTEGER NOT NULL DEFAULT 10,
			value_spec TEXT NOT NULL DEFAULT '{}',
			notes      TEXT,
			enabled    INTEGER NOT NULL DEFAULT 1,
			last_priced TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS mystery_pack_games (
			pack_id           TEXT NOT NULL REFERENCES mystery_packs(id) ON DELETE CASCADE,
			title             TEXT NOT NULL,
			steam_app_id      TEXT,
			retail_price_usd  REAL,
			keyshop_price_usd REAL,
			price_updated_at  TEXT,
			PRIMARY KEY (pack_id, title)
		)`,
		`CREATE TABLE IF NOT EXISTS mystery_pack_analysis (
			pack_id              TEXT PRIMARY KEY REFERENCES mystery_packs(id) ON DELETE CASCADE,
			analyzed_at          TEXT NOT NULL,
			pack_price_usd       REAL,
			pool_size            INTEGER,
			overlap_count        INTEGER,
			new_games_count      INTEGER,
			keyshop_value_total  REAL,
			keyshop_value_new    REAL,
			roi_keyshop          REAL,
			roi_per_key          REAL,
			variance_score       INTEGER,
			recommendation       TEXT,
			overlap_titles       TEXT,
			notable_games        TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS mystery_pack_scrape_queues (
			id         TEXT PRIMARY KEY,
			scraped_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			pages_json TEXT NOT NULL,
			applied_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS mystery_pack_offers (
			pack_id    TEXT NOT NULL REFERENCES mystery_packs(id) ON DELETE CASCADE,
			seller_id  TEXT NOT NULL REFERENCES mystery_pack_sites(id) ON DELETE CASCADE,
			price_usd  REAL NOT NULL,
			url        TEXT,
			valid_until TEXT,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (pack_id, seller_id)
		)`,
		`CREATE TABLE IF NOT EXISTS mystery_pack_price_history (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			pack_id    TEXT NOT NULL REFERENCES mystery_packs(id) ON DELETE CASCADE,
			seller_id  TEXT NOT NULL,
			price_usd  REAL NOT NULL,
			url        TEXT,
			recorded_at TEXT NOT NULL
		)`,
		// `enrichment_queue` was write-only — nothing ever drained it — so the code
		// that used it now enriches directly. Dropping it is safe: the table has
		// never held a row (measured 2026-09-17, 0 rows and 0 games marked
		// 'manual'), and nothing reads it. Idempotent, like the rest of this list.
		`DROP TABLE IF EXISTS enrichment_queue`,
		`CREATE INDEX IF NOT EXISTS idx_game_genres_game_id ON game_genres(game_id)`,
		`CREATE INDEX IF NOT EXISTS idx_game_tags_game_id ON game_tags(game_id)`,
		`CREATE INDEX IF NOT EXISTS idx_game_stores_game_id_owned ON game_stores(game_id, owned)`,
		`CREATE INDEX IF NOT EXISTS idx_games_visible ON games(is_hidden, parent_id)`,
		`CREATE INDEX IF NOT EXISTS idx_games_igdb_id ON games(igdb_id)`,
		`INSERT OR IGNORE INTO price_thresholds (id, label, max_price) VALUES (1, 'Instant Buy', 2.00)`,
		`INSERT OR IGNORE INTO price_thresholds (id, label, max_price) VALUES (2, 'Consider', 5.00)`,
		`INSERT OR IGNORE INTO price_thresholds (id, label, max_price) VALUES (3, 'Moderate', 10.00)`,
		`INSERT OR IGNORE INTO price_thresholds (id, label, max_price) VALUES (4, 'Sale Watch', 20.00)`,
	}
	for _, stmt := range additive {
		if _, err := sqlDB.Exec(stmt); err != nil {
			if !strings.Contains(err.Error(), "duplicate column") {
				return err
			}
		}
	}
	return migrateStoreConstraints(sqlDB)
}

// migrateStoreConstraints drops the hardcoded CHECK constraints on store columns
// to allow arbitrary storefronts from Playnite.
func migrateStoreConstraints(db *sql.DB) error {
	var sqlText string
	err := db.QueryRow("SELECT sql FROM sqlite_master WHERE type='table' AND name='game_stores'").Scan(&sqlText)
	if err != nil {
		return err
	}

	// If the schema still has the CHECK constraint, rebuild the tables.
	if strings.Contains(sqlText, "CHECK (store IN") {
		log.Println("Migrating database to remove store CHECK constraints...")
		_, err = db.Exec(`
			PRAGMA foreign_keys=off;
			BEGIN TRANSACTION;
			
			-- game_stores
			ALTER TABLE game_stores RENAME TO _game_stores_old;
			CREATE TABLE game_stores (
				game_id     TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
				store       TEXT NOT NULL,
				store_id    TEXT,
				store_url   TEXT,
				owned       INTEGER NOT NULL DEFAULT 1,
				owned_since TEXT,
				PRIMARY KEY (game_id, store)
			);
			INSERT INTO game_stores SELECT * FROM _game_stores_old;
			DROP TABLE _game_stores_old;
			CREATE INDEX idx_game_stores_store    ON game_stores(store);
			CREATE INDEX idx_game_stores_owned    ON game_stores(owned);
			CREATE INDEX idx_game_stores_store_id ON game_stores(store_id);

			-- game_install_sources
			ALTER TABLE game_install_sources RENAME TO _game_install_sources_old;
			CREATE TABLE game_install_sources (
				game_id            TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
				device_id          TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
				volume_id          TEXT REFERENCES storage_volumes(id),
				install_path       TEXT,
				install_size_bytes INTEGER,
				runner             TEXT,
				last_seen          TEXT NOT NULL DEFAULT (datetime('now')),
				PRIMARY KEY (game_id, device_id)
			);
			INSERT INTO game_install_sources SELECT * FROM _game_install_sources_old;
			DROP TABLE _game_install_sources_old;
			CREATE INDEX idx_install_sources_game_id   ON game_install_sources(game_id);
			CREATE INDEX idx_install_sources_device_id ON game_install_sources(device_id);

			-- wishlist_stores
			ALTER TABLE wishlist_stores RENAME TO _wishlist_stores_old;
			CREATE TABLE wishlist_stores (
				wishlist_id TEXT NOT NULL REFERENCES wishlist_entries(id) ON DELETE CASCADE,
				store       TEXT NOT NULL,
				store_id    TEXT,
				store_url   TEXT,
				PRIMARY KEY (wishlist_id, store)
			);
			INSERT INTO wishlist_stores SELECT * FROM _wishlist_stores_old;
			DROP TABLE _wishlist_stores_old;

			COMMIT;
			PRAGMA foreign_keys=on;
		`)
		if err != nil {
			log.Printf("Migration failed: %v", err)
			return err
		}
		log.Println("Store constraint migration complete.")
	}
	return nil
}
