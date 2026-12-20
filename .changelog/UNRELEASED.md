# Unreleased Changes

**Instructions:**
1. Add one-liners below as you make changes
2. Before committing, review this file
3. At session start, ask Claude to "consolidate and commit changelog entries"
4. Claude will move entries to appropriate CHANGELOG.md files and clear this file

---

## Top-Level Changes (Major only)
- Added a Selection Basket decision page (`/basket`) seeded by reconciling the four screening CSVs against the catalog, with independent short (<10h), pick-up-and-play, video-opportunity and short×video views, personal/content filters (minutes, energy, device, recording intent, status), per-game basket metadata, and a game-detail playtime/basket card (2026-12-19)
- Added an HLTB-format CSV import path (`/basket/import-hltb`) that stores matched playtime evidence, polls, source date and match confidence separately from the catalog, keeps unmatched/ambiguous rows for review, and falls back to provisional screening estimates; no dataset is bundled because the suggested community snapshot has no declared license (2026-12-19)
- Added library collections: Steam library collections can be exported from the local Steam client (`scripts/export-steam-collections.sh`) and uploaded on the Sync page as read-only categories; local collections can be created, renamed, deleted and assigned to games from any storefront (2026-12-16)
- Split the Sync page into Full Sync, Ownership Only, Wishlists Only, Enrichment Only and Pricing Only actions sharing the same pipeline steps, with per-card last-run timestamps and action buttons locked while a sync runs (2026-12-16)
- Wishlist pricing now uses ITAD alone to store an on-sale boolean; GG.deals comparison and reseller scraping are removed, and storefront attribution is no longer shown (2026-12-16)
- Library tiles owned on multiple stores now show one store badge plus an owned-store count instead of a badge per storefront (2026-12-16)
- Simplified the Review Queue page: removed the explanatory copy and tightened the rows (2026-12-16)
- Removed the Install State and Playnite Library Sync sections from the Sync page; Humble Bundle and itch.io now appear in the library Store filter and manual Add Game store selector (2026-12-16)
- Heroic library export/import now covers Heroic 3.0's new stores as well: Steam, itch.io and Humble Bundle (alongside Epic Games and Amazon Games). Not-connected stores in Heroic's cache are skipped with a message instead of failing the export (2026-12-16)
- Added `scripts/export-heroic.sh` wrapper that finds the local Heroic cache directory and runs `export_heroic_library.py` (2026-12-16)
- Added a manual Heroic library import: run `scripts/export_heroic_library.py` on the Heroic machine and upload `heroic_library.json` on the Sync page to update Epic and Amazon Games ownership; Full Sync also picks up `heroic_library.json` from the data directory automatically. Epic DLC entries are imported as DLC-flagged rows with a DLC badge, and game cards now show the existing "Has DLC" indicator when contents are present; removed the unrouted legacy Heroic upload handler and the unused `heroic.library_path` setting (2026-12-16)
- Games that stores list under a different name than IGDB shows are now found: IGDB keeps an **alternative-names index**, and asking it recovered **10 of the 55** rows that matched nothing under their own name — three of them exactly (`UBERMOSH:BLACK` is IGDB's `Ubermosh: Black`) plus `Grand Theft Auto V Legacy` → `Grand Theft Auto V`. It is tried only when every name-based query has failed, so it costs nothing on a normal search. The queue went **221 → 231** rows with a candidate, 57 → **47** without (2026-09-17)
- **The scorer is not being changed, and that is now a measured decision rather than an opinion.** Ranking the four options against the 50 verdicts you've given: the shipped scorer puts the confirmed entry first in **39/50**, a coverage-based reshuffle manages **43/50** — but it also swaps in wrong-but-longer names on 16 rows of the queue (`Temple of Elemental Evil` → `Dungeons & Dragons Online: The Temple of Elemental Evil`, `Deus Ex GOTY` → `Deus Ex: Human Revolution`), so it is not the improvement it looks like. Every option leaves the same 12 rejections ranked first. **No confirmed answer is missing from the search results — 0 of 50** — so the search reaches every game you approved (2026-09-17)
- Bracketed notes now come out of a title wherever they sit, not only at the end: the eight `Heroes Chronicles [Chapter N] - …` rows and both `Leisure Suit Larry (VGA)` rows matched **nothing** until the marker left the middle of the query. **10 of the 67** rows still empty gained a candidate; of the 30 rows that already had one and carry a bracket, **none scored worse** (2026-09-17)
- **The match review search box works.** Searching a title used to offer the wrong games: IGDB's `search` is a conjunction over *every* word matched against summaries too, and its ranking put the correct entry for `Against the Storm` at position 10 while the query asked for 5. The search now also looks the title up **by name**, asks for 25 rows instead of 5, and drops its platform filter. Across the 110 rows that had no candidate, exact matches went **1 → 10** and usable candidates **7 → 48**; the queue went from 168 to **211** rows with a candidate. `Against the Storm` now resolves to the game itself instead of `Metal Storm` (2026-09-17)
- Subtitles are searched on both possible heads, and the first attempt at that matched `Warhammer 40,000: Dawn of War II` to **Dawn of War — the wrong game**. A title is now cut at its *last* separator first (`…Dawn of War II - Anniversary Edition` → `…Dawn of War II`) and at its *first* only as a fallback (`Fallout 2: A Post Nuclear Role Playing Game` → `Fallout 2`). Both cases previously returned **nothing at all** (2026-09-17)
- Matching now sees through concatenated words: `Dragonview` scored **zero** against IGDB's `Dragon View` and the correct entry was thrown away (2026-09-17)
- The match queue can finally find games whose titles carry store decoration. IGDB's search is literal and returned **nothing at all** for `Batman: Arkham Asylum GOTY Edition`, `Baldur's Gate: The Original Saga`, `Astebreed: Definitive Edition` and 143 others, so no amount of scoring could help. Stripping the decoration from the *query* only — scoring still sees the stored title — gained candidates for **38 of the 148** rows with none, taking the queue from 130 to **168**, with nothing regressed (2026-09-17)
- Each candidate row now offers a **shortlist** — the best match plus up to two alternatives, each one click to take. Rejecting a candidate promotes the next alternative from the list already on file, with no extra API call. Measured on live: 501 candidates across 168 games, and 117 rows with alternatives to show (2026-09-17)
- Removed `enrichment_queue`, which nothing ever drained, and fixed all **three** places that relied on it: `/review`'s manual match linked a game and never enriched it, the **Rehydrate** button answered "Queued." while doing nothing at all, and manual game add linked without fetching. All three now enrich through the same path the rest of the app uses (2026-09-17)
- **Your saved match verdicts now apply to the library.** Games you marked yes are linked to their IGDB entry and fully re-enriched, and games you marked no have the rejected entry remembered so it is never offered again and are searched afresh. On the first run: **50 games linked and re-enriched**, 31 re-matched, 5 with nothing else to offer, 0 errors — games holding an IGDB id went **3060 → 3110**, and every one of the 3388 games has cover art (2026-09-17)
- Pressing **Find candidates** on the match review page now actually shows its progress — it was pointing at an element that did not exist and would have polled the wrong status endpoint. The Apply button was built on the corrected pattern (2026-09-17)
- The **Match Review** page became workable: each candidate now carries IGDB's summary, genres, platforms and a link to its IGDB entry, and every row has its own IGDB search box, so a pairing can be judged — or replaced — without leaving the queue. This targeted the 143 of 242 undecided rows that had **no candidate at all** and could not be started. Picking a result saves it and marks the row yes at once; all **99** undecided candidates now hold evidence, and the re-seed moved **0** of the 242 pairings (2026-09-17)
- A **Match Review** page (`/match-review`) puts each unmatched game beside the best IGDB candidate found for it, with a Yes/No verdict and an explicit Save so the queue can be worked through over several sittings. The search behind it is deliberately looser than enrichment — nothing it finds is applied until you rule on it — and on live it produced candidates for **185 of 328** games with 0 errors (2026-09-17)
- IGDB's developer and publisher are now stored, and the title matcher tolerates spelling: `publisher` was empty on **all** games because no code path ever wrote it, and the fetch never asked for companies. With `™`/`®`/`©` stripped from the search string, `&` folded to `and`, and roman numerals normalised to arabic, an enrichment pass matched **100 of the 428** never-matched games where the old exact-title test matched 3 — filling 92 publishers and 26 developers, with 0 errors (2026-09-17)
- The last 2 mergeable duplicate pairs are gone: `DATA-002`'s conflict guard counted `owned = 0` reference links that no query reads, so Wasteland 2: Director's Cut and Heretic were left duplicated after their blockers were deleted. 3388 games now, 5 duplicate groups remaining — each holding two genuine owned store ids for one store (2026-09-17)
- The library holds 3390 games rather than 4101: 711 duplicate rows created by the Playnite rollout in April were merged into their originals and deleted, leaving nothing without a store link. Duplicate titles (Dragon Age: Origins ×8, Fallout 2 ×5) now appear once (2026-09-17)
- Playnite is no longer the GOG owner: the embedded script skips `gog` entries (the server syncs GOG itself), while every other store keeps arriving through it, and Playnite runs are now visible in Recent Activity (2026-09-16)
- Prices now refresh themselves once a day — a price-only scheduled sync (ITAD + GG.deals, ~8s) with the full sync left manual at ~15 minutes (2026-09-16)
- Switched the pricing provider to ITAD so `best_current_store` and price history hold real storefront names; GG.deals is kept as a comparison source and feeds a "cheaper on GG.deals" callout (2026-09-16)
- Removed the dead `sqlc.yaml` + `queries/` scaffolding — `db/store.go` is the only query source; CLAUDE.md stack line updated to match (2026-09-16)
- Fixed CLAUDE.md deploy/dev paths to ~/code/nisaba (dead Nextcloud scheme removed); git remotes corrected: origin → Forgejo SSH :2222, GitHub demoted to `github` mirror remote, token-embedded HTTP remote removed (2026-07-10)
- Added Playnite-to-Nisaba automated library sync via PowerShell (2026-04-26)
- Added support for dynamic storefronts (Xbox, Itch, Battle.net, etc.) via database migration
- Added Chrome extension scrape API for mystery pack integration (2026-04-24)
- Added template caching, performance indexes, library pagination (2026-06-28)
- Added wishlist autoclean pipeline (link by IGDB → link by store → delete linked) (2026-06-28)
- Simplified sync page to core cards only (2026-06-28)
- Added price threshold system with 4 seeded defaults (2026-06-28)
- Added 3 lowest prices display on wishlist detail pages (2026-06-28)

## db/ Changes
- Added `WishlistResolvedTitles()` so the Steam wishlist sync reuses stored titles instead of re-fetching them (2026-12-20)
- Added `UpsertWishlistBatch()`, writing wishlist entries and their store links in one transaction, replacing per-row `UpsertWishlistEntry()` / `UpsertWishlistStoreLink()` (2026-12-20)
- Added `basket_screening_rows`, `basket_candidates`, `basket_items` and `hltb_estimates` schema plus store methods to reconcile screening rows, rebuild candidates, save/remove basket items, and summarize HLTB coverage; queries for the basket pool join catalog/screening/basket/HLTB views without modifying catalog identity (2026-12-19)
- Added `collections` and `game_collections` tables (Steam-sourced collections read-only, local collections editable) plus store methods to list/filter/assign them and replace Steam collection membership (2026-12-16)
- Added additive `wishlist_entries.on_sale` column and dropped GG.deals comparison/reseller price writers; pricing updates no longer store a storefront or append price history (2026-12-16)
- Added additive `games.is_dlc` column and wired `HasSeparateDLC` to real DLC contents/children so the library "Has DLC" indicator renders (2026-12-16)
- DLC identification is now library-wide: shared title detection runs on every `InsertGame` path, existing rows are backfilled at startup, and the library has a DLC quick filter (2026-12-16)
- `match_review_candidates` stores the ranked candidates behind the shortlist; `enrichment_queue` is dropped as write-only dead code (2026-09-17)
- New `sync/enrich_single.go` provides the single-game link-and-enrich path shared by `/review`, `Rehydrate` and manual game add, replacing the broken `SetIGDBMatch` + `EnqueueEnrichment` pair (2026-09-17)
- `sync/igdb_search_test.go` pins the search cleaning with 28 cases, 17 of them real library titles that previously returned nothing (2026-09-17)
- `match_review_rejections` remembers IGDB entries ruled out per game, so a re-match returns something different instead of the same wrong candidate. A rejected entry can never be re-offered, while a deliberate manual pick still overrides it (2026-09-17)
- Candidate evidence was filled for the 86 review rows already ruled on, using the `igdb_id` already stored rather than re-running a search, and updating only the four evidence columns — so no candidate, confidence or verdict could move. All **185** candidates now carry evidence (2026-09-17)
- `match_review` gains `summary`, `genres`, `platforms` and `igdb_url`, filled when a candidate is found rather than fetched per page view; `SetManualMatch` writes a hand-picked entry unconditionally and sets `decision = 1`, because choosing the match is the verdict (2026-09-17)
- IGDB fetches now include `platforms.name`, which the review page shows; `CandidateFromGame` is the single place an IGDB entry becomes a review candidate, used by both the finder and the manual pick (2026-09-17)
- Added the `match_review` table: one row per unmatched game holding the best IGDB candidate and a **three-valued** verdict (`NULL` undecided / 1 correct / 0 wrong), so a review can be paused and resumed. Store methods list, count, save decisions, upsert a candidate, and return the set of already-matched IGDB ids (2026-09-17)
- `EnrichGame` now writes `developer` and `publisher`, both through `COALESCE` so an IGDB match fills a gap without overwriting a value a sync or a hand entry already supplied; `EnrichGameParams` carries both (2026-09-17)
- `multi_store_owned` now counts the game's own owned store links instead of looking for another game row sharing its `igdb_id`. The old test reported 796 games as owned on multiple stores where 102 are — 786 false positives and 92 false negatives (2026-09-17)
- Added additive `gg_deals_price` / `gg_deals_url` columns to wishlist_entries, with `UpdateWishlistGGDealsComparison()` — GG.deals comparison only, ITAD keeps owning best_current_* and history (2026-09-16)
- Narrowed the ListGames multi_store_owned EXISTS to a nested EXISTS — the JOIN-inside-EXISTS shape cost ~2.5s per library page under the pure-Go SQLite driver (2026-09-16)
- Added FindGameByTitle() and makeSortTitle() for robust deduplication (2026-04-27)
- Removed restrictive CHECK constraints from game_stores, wishlist_stores, and game_install_sources
- Added mystery_pack_scrape_queues table for queueing scraped data
- Added mystery_pack_offers table for multi-seller price tracking
- Added mystery_pack_price_history table for price snapshots
- Added 12 new store methods for queue, offer, and price history management
- Added ListWishlistTitleIndex() for game title matching
- Added LinkWishlistToLibraryByStore() and DeleteLinkedWishlistEntries() for autoclean (2026-06-28)
- Added CountMatchingGames() for pagination count queries (2026-06-28)
- Added LowestPrices() using window function for top-3 store prices (2026-06-28)
- Added migration: game_genres(game_id), game_tags(game_id), game_stores(game_id, owned), games(is_hidden, parent_id), games(igdb_id) indexes (2026-06-28)
- Added migration: price_thresholds table with 4 seeded default rows (2026-06-28)

## handlers/ Changes
- Added the Selection Basket page (`/basket`) with independent views, personal/content filters, per-item edit/remove and quick-add routes, plus screening CSV and HLTB CSV upload handlers; game detail now shows a Basket & Play Time card (2026-12-19)
- Added the Collections page (`/collections`), game-detail collection assignment/removal, library sidebar collection filters and the Sync page Steam Collections Import upload handler (2026-12-16)
- Fixed game detail store links to use the `sql.NullString` value so the `↗` button opens the actual store URL in the same tab instead of `#ZgotmplZ` (2026-12-16)
- Added `POST /sync/ownership` for the Ownership Only card and per-card last-run timestamps on the Sync page; sync action buttons now disable while any sync job is running (2026-12-16)
- Removed the mystery packs section (navigation, pages, routes, API, analysis/sync code, templates and GG.deals settings card); existing database tables are left untouched (2026-12-16)
- Fixed the wishlist **Already owned** filter to use the same owned-match logic as the **In Library** badge instead of only checking `library_id` (2026-12-16)
- Wishlist entries now show an **In Library** marker whenever the game matches an owned library game by library link, IGDB id or owned store link, not only when `library_id` was already set (2026-12-16)
- Full sync pricing step is now a single ITAD on-sale check; GG.deals and reseller steps removed (2026-12-16)
- Heroic upload imports now run as a background job: the Sync status box switches to "Importing Heroic library…" immediately and polls until the import summary appears, instead of blocking for 40–70 seconds with no feedback (2026-12-16)
- Sync page no longer computes the last install-sync label for the removed Install State card; library page always includes itch.io and Humble Bundle store filters (2026-12-16)
- Heroic import store mapping recognizes Steam, itch.io and Humble Bundle; library badges cover the new store keys and `storeShortLabel` labels itch.io (2026-12-16)
- Added `POST /sync/heroic`, which accepts an uploaded Heroic JSON export and imports Epic and Amazon ownership as a `sync_log` type `ownership` run (2026-12-16)
- Added a DLC quick filter to the library sidebar and shared title-based DLC flagging for all game rows (2026-12-16)
- Added `/match-review` with a side-by-side queue, a persisted Yes/No verdict per game, filter tabs (undecided / yes / no / all) and a background candidate search with a progress bar. Rows with a candidate sort first, candidates already matched to another game are flagged, and a cleared radio writes the row back to undecided rather than keeping its old answer (2026-09-17)
- The full sync now enriches wishlist entries as well as games. The wishlist pass had no caller since commit 9557160, so every entry added after 2026-04-23 arrived with no IGDB id and no cover art — 396 of 676 on the live database (2026-09-17)
- Playnite runs record to `sync_log` and `sync_errors` as type `ownership`; the old `playnite` value failed the schema's CHECK, so those runs and their errors were silently discarded and never reached Recent Activity (2026-09-16)
- The full sync no longer runs a GOG wishlist pass — Steam is the only wishlist source, and the GOG settings card now documents itself as the library's credentials (2026-09-16)
- Wishlist views show the GG.deals price where ITAD has no price, labelled GG.deals, instead of "no pricing data" (2026-09-16)
- `storeShortLabel` maps ITAD storefront names (Humble Store → Humble, Epic Game Store → Epic, GreenManGaming → Green Man Gaming, Blizzard → Battle.net) and falls back to the raw value, never blank (2026-09-16)
- Full sync now runs ITAD as the authoritative pricing step, then GG.deals as a comparison step; an unconfigured ITAD key logs and continues instead of failing the run (2026-09-16)
- Added POST /api/sync/playnite for automated library updates (2026-04-26)
- Added Playnite sync card to Sync UI with copyable PowerShell script
- Added Sync API Secret to settings for securing automated syncs
- Replaced Heroic import UI with automated Playnite sync
- Added POST /api/mystery-packs/scrape/queue for data ingestion with validation
- Added GET /api/mystery-packs/scrape/review for diff computation
- Added POST /api/mystery-packs/scrape/apply for user-approved changes
- Added template caching — pre-parse all page templates at startup (2026-06-28)
- Added cleanupWishlistLinks() helper used by all sync handlers (2026-06-28)
- Simplified sync page — removed individual sync routes, kept 4 core cards (2026-06-28)
- Added library pagination with page selector (200 games/page) (2026-06-28)
- Added timing logging to library handler (>100ms threshold) (2026-06-28)
- Added storeShortLabel template func with improved store name mapping (2026-06-28)
- Added 3 lowest prices display to wishlist detail page (2026-06-28)

## sync/ Changes
- Steam wishlist sync no longer re-fetches names for the whole wishlist on every run: titles already resolved in the wishlist are reused, and remaining unknown titles are fetched concurrently instead of through sequential 300/500 ms passes (an 820-entry sync was taking ~10 minutes because the multi-app `appdetails` request now returns HTTP 400; missing titles only) (2026-12-20)
- Steam wishlist sync writes its entries and store links in one batch transaction instead of 1,600+ individual SQLite writes (2026-12-20)
- HLTB CSV imports now merge/upsert matched evidence per HLTB id and catalog game, so delta imports preserve earlier estimates; added matched-row CSV export and a targeted local Chrome scraper (`scripts/scrape_hltb.mjs`) for library-only snapshots, including a `--server` round-trip mode that logs in, downloads the library and current HLTB CSV, scrapes, and uploads the result (2026-12-19)
- Added screening CSV reconciliation (`ImportBasketScreening`) matching normalized title, year, developer, store and platform with deterministic catalog-duplicate selection, plus HLTB CSV streaming import (`ImportHLTB`) with stable-id-first matching, ambiguous/unmatched capture, and duration distribution reporting; tests cover both paths against the real schema (2026-12-19)
- Added `ImportSteamCollections` and `scripts/export_steam_collections.py` to read Steam client cloud-storage collections and refresh read-only Steam collections in Nisaba; Ownership/Full Sync also auto-imports `steam_collections.json` from the data directory (2026-12-16)
- ITAD pricing records `on_sale` from the deal's `cut` and no longer stores storefront names or deal URLs; removed `sync/ggdeals.go` pricing sync, `sync/resellers.go`, `sync/allkeyshop.go` and `sync/chromeclient.go` (2026-12-16)
- Heroic importer now accepts Steam, itch.io and Humble Bundle entries; GOG remains skipped in favour of the daily server sync (2026-12-16)
- Replaced the dead three-file Heroic importer with a parser for the flat Heroic JSON export; GOG entries are skipped because the daily server sync owns that store (2026-12-16)
- `altNameGames` asks IGDB's separate `alternative_names` endpoint and resolves the hits to games; `SearchGame` consults it only after every name-based form has failed, so two requests are paid only by rows that would otherwise come back empty. Measured 10 of 55 recovered, 3 exact — and 2 wrong, because the store's `Football Manager 2024 Pre-game editor` is a tool that the index maps to the game (2026-09-17)
- `IGDBClient.post` is now the single place a request leaves the package, so the 4-requests-per-second floor applies to every endpoint and cannot be bypassed by adding one (2026-09-17)
- `stripBracketSegments` removes every `(…)` / `[…]` group from a search query wherever it sits, including one that never closes; a mid-title marker like `[Chapter 1]` was why a whole series found nothing. A decorator removal can reopen a gap before punctuation, so the separator cleanup runs again after cleaning (2026-09-17)
- Considered and **not built**: anchoring on the de-spaced title, for names IGDB concatenates and the store does not (`MDK 2` → IGDB's `MDK2`, an exact match). It recovers 1 row of 67, the search box finds it as soon as `MDK2` is typed, and the form would cost 270ms on every search. Measured numbers kept in `MATCH-008` (2026-09-17)
- A title search is now two sources merged: a **name-anchored** `where name ~ *"…"*` lookup, which cannot return summary noise and cannot be outranked, ahead of IGDB's ranked search, which reaches variants a name lookup cannot (`Battle Isle 2` → `Battle Isle 2200`). Both ask for 25 rows; a subtitle is retried on both of its possible heads, narrowest first (2026-09-17)
- `SearchGamePC` is gone and the platform filter with it — `where platforms = (6)` did not merely drop console rows, it returned a different result set and pushed exact matches further down, while `bestMatch` already prefers a PC entry among exact names (2026-09-17)
- IGDB pacing now lives in `IGDBClient.query`, the single funnel every call passes through. Every caller paced itself at 250ms per *game*, so a search that is now two to six requests would have put two to four times that rate on the wire (2026-09-17)
- `RankSearchResults` orders the review page's search hits by the same scorer the queue uses, so the entry that *is* the searched title comes first rather than whatever IGDB ranked first (2026-09-17)
- `scoreMatch` treats spacing as insignificant for the exact tier: stores write `Dragonview` where IGDB writes `Dragon View`, and disjoint tokens scored that zero (2026-09-17)
- Added `FindMatchCandidates` + `scoreMatch`: for every unmatched game, search IGDB and store the best-ranked candidate with a confidence label (exact / prefix / contains / tokens / weak). It writes only to `match_review` — never to `games` — and skips games already ruled on, so it is safe to re-run. Two guards keep the loose tiers honest: partial-title tests need two words on the shorter title (`Diablo` must not rank `Diablo IV` as a prefix), and a roman numeral must round-trip canonically to count as one (2026-09-17)
- The IGDB fetch requests `involved_companies.company.name`, `.developer` and `.publisher`, so enrichment can finally learn who made a game; `IGDBGame` gains `DeveloperName()` / `PublisherName()` (2026-09-17)
- Title matching now equates three classes of spelling variant and nothing more: `searchTitle()` drops `™`/`®`/`©` before the search (a `®` made the query return zero results), `normalizeTitle()` expands `&` to `and`, and canonical roman-numeral tokens become arabic via `romanToArabic()`/`toRoman()` — so `Might and Magic VI` matches `6` and `Orcs & Humans` matches `Orcs and Humans` (2026-09-17)
- Removed `sync/gog_wishlist.go` — the retired GOG wishlist pass (2026-09-16)
- Added `sync/gog_library.go` — the GOG library syncs itself once a day (`sync.gog_hour`, default 11 = 07:00 US Eastern) from the library view, 11 requests for the whole account, in its own window so the price run stays price-only (2026-09-16)
- Added `sync/gog_auth.go` — GOG access tokens now refresh themselves from the stored refresh token (`gog.client_secret`), replacing the expiry check that rejected tokens GOG still accepts (2026-09-16)
- Added `sync/schedule.go` — a daily price-only sync (`sync.price_hour`, default 11 = 07:00 US Eastern) that skips while another sync runs, skips without an ITAD key, and catches up after downtime (2026-09-16)
- ITAD ID resolution is now one bulk `POST /lookup/id/shop/61/v1` per 100 Steam App IDs — 11 requests for the whole wishlist instead of ~609, which was 6× the key's 100-per-5-minute budget; the whole pricing pass dropped from ~13 minutes to 16.5 seconds (2026-09-16)
- ITAD now writes `best_price_url` from the response's `current.url`, so deal links keep their affiliate tags rather than being reconstructed (2026-09-16)
- Added standalone sync_playnite.ps1 PowerShell script for Playnite SDK (2026-04-26)
- Added 'Steam Family Sharing' category filter to Playnite sync script
- Added batching support (size: 50) and robust sanitization to Playnite sync
- Added game title suffix stripping (Steam Key, Global, PC, ROW, Windows, etc.)
- Added DescriptionSimilarity() for change detection using Jaccard similarity
- Added MatchGameTitle() for local library/wishlist matching before IGDB
- Added NormalizePack() for URL-safe pack ID slug generation

## schema/ Changes
- Documented the selection basket tables (`basket_screening_rows`, `basket_candidates`, `basket_items`, `hltb_estimates`) and their indexes (2026-12-19)
- Added mystery_pack_scrape_queues with ISO timestamps and applied_at tracking
- Added mystery_pack_offers with seller-specific pricing and validity dates
- Added mystery_pack_price_history for trend analysis and price auditing

---

**Format:** One-liner per bullet. Include date if notable: `- Added X feature (2026-04-23)`

**Examples:**
- `- Replaced ITAD with gg.deals API for Steam pricing (2026-03-07)`
- `- Added store page HTML scrape fallback for wishlist name resolution`
- `- Fixed arrow visibility on game detail store links`

## spec/ Changes
- `spec/igdb-search.md`-style finding recorded in `PRODUCT-11.md` and `MATCH-008.md`: `search` is an AND over every term matched against summaries, so `search "Fallout 2: A Post Nuclear Role Playing Game"` returns **nothing**; `where name = "…"` is case-**sensitive** while `~ *"…"*` is not; a wildcard lookup is unordered, so a small limit can drop the exact entry (2026-09-17)
- Added executable specification: SESSION_SEED.md, spec/ (PRODUCT, contracts, tasks.yaml, context-map, STATE, ACCEPTANCE, OPEN), scripts/spec-validate.sh + spec-next.sh (2026-08-01)
