package db

import (
	"database/sql"
	"strings"
)

// ── Basket / selection ───────────────────────────────────────────────────────

// BasketCatalogGame is the catalog slice used to reconcile screening rows and
// HLTB entries against existing games. Catalog identity is never modified by
// these imports.
type BasketCatalogGame struct {
	ID          string
	Title       string
	Developer   string
	ReleaseYear string
	Stores      []string
	Windows     bool
	Mac         bool
	Linux       bool
}

// ListBasketCatalog returns every visible, non-DLC top-level game for matching.
func (s *Store) ListBasketCatalog() ([]BasketCatalogGame, error) {
	rows, err := s.db.Query(`
SELECT g.id, g.title, COALESCE(g.developer, ''),
       COALESCE(strftime('%Y', g.release_date), ''),
       g.windows, g.mac, g.linux,
       COALESCE((SELECT GROUP_CONCAT(store)
                 FROM game_stores WHERE game_id = g.id AND owned = 1), '')
FROM games g
WHERE g.is_hidden = 0 AND g.parent_id IS NULL AND g.is_dlc = 0
ORDER BY g.sort_title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []BasketCatalogGame
	for rows.Next() {
		var g BasketCatalogGame
		var storesRaw string
		if err := rows.Scan(&g.ID, &g.Title, &g.Developer, &g.ReleaseYear,
			&g.Windows, &g.Mac, &g.Linux, &storesRaw); err != nil {
			return nil, err
		}
		if storesRaw != "" {
			g.Stores = strings.Split(storesRaw, ",")
		}
		result = append(result, g)
	}
	return result, rows.Err()
}

// BasketScreeningRow is one source row from a screening CSV, with its
// reconciliation result against the catalog.
type BasketScreeningRow struct {
	ID                      int64
	SourceFile              string
	SourceRow               int
	SourceLines             string
	Title                   string
	Year                    string
	Developer               string
	Platforms               string
	Stores                  string
	Genres                  string
	FilterKind              string
	Assessment              string
	Rationale               string
	SessionType             string
	PublishedTimeHours      *float64
	PublishedTimeText       string
	TimeSourceType          string
	TimeSourceURL           string
	TimeLookupURL           string
	CoverageRationale       string
	YouTubeAssessment       string
	ObservedYouTubeEvidence string
	ExampleVideoURL         string
	YouTubeSearchURL        string
	SourcePriority          *int
	GameID                  string
	MatchStatus             string
	MatchMethod             string
	ImportedAt              string
}

func basketNullString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func basketNullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func basketNullInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// ReplaceScreeningFile replaces the stored rows for one source CSV.
func (s *Store) ReplaceScreeningFile(sourceFile string, rows []BasketScreeningRow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM basket_screening_rows WHERE source_file = ?`, sourceFile); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
INSERT INTO basket_screening_rows (
    source_file, source_row, source_lines, title, year, developer, platforms, stores, genres,
    filter_kind, assessment, rationale, session_type,
    published_time_hours, published_time_text, time_source_type, time_source_url, time_lookup_url,
    coverage_rationale, youtube_assessment, observed_youtube_evidence, example_video_url, youtube_search_url,
    source_priority, game_id, match_status, match_method
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, r := range rows {
		var gameID any
		if r.GameID != "" {
			gameID = r.GameID
		}
		if _, err := stmt.Exec(
			sourceFile, r.SourceRow, r.SourceLines, r.Title, r.Year, r.Developer, r.Platforms, r.Stores, r.Genres,
			r.FilterKind, r.Assessment, r.Rationale, r.SessionType,
			basketNullFloat(r.PublishedTimeHours), r.PublishedTimeText, r.TimeSourceType, r.TimeSourceURL, r.TimeLookupURL,
			r.CoverageRationale, r.YouTubeAssessment, r.ObservedYouTubeEvidence, r.ExampleVideoURL, r.YouTubeSearchURL,
			basketNullInt(r.SourcePriority), gameID, r.MatchStatus, r.MatchMethod,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListBasketScreeningRows returns every stored screening row.
func (s *Store) ListBasketScreeningRows() ([]BasketScreeningRow, error) {
	rows, err := s.db.Query(`
SELECT id, source_file, source_row, COALESCE(source_lines, ''), title, COALESCE(year, ''),
       COALESCE(developer, ''), COALESCE(platforms, ''), COALESCE(stores, ''), COALESCE(genres, ''),
       filter_kind, COALESCE(assessment, ''), COALESCE(rationale, ''), COALESCE(session_type, ''),
       published_time_hours, COALESCE(published_time_text, ''), COALESCE(time_source_type, ''),
       COALESCE(time_source_url, ''), COALESCE(time_lookup_url, ''),
       COALESCE(coverage_rationale, ''), COALESCE(youtube_assessment, ''), COALESCE(observed_youtube_evidence, ''),
       COALESCE(example_video_url, ''), COALESCE(youtube_search_url, ''),
       source_priority, COALESCE(game_id, ''), match_status, COALESCE(match_method, ''),
       COALESCE(imported_at, '')
FROM basket_screening_rows
ORDER BY source_file, source_row`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []BasketScreeningRow
	for rows.Next() {
		var r BasketScreeningRow
		var pubTime sql.NullFloat64
		var priorityInt sql.NullInt64
		if err := rows.Scan(
			&r.ID, &r.SourceFile, &r.SourceRow, &r.SourceLines, &r.Title, &r.Year,
			&r.Developer, &r.Platforms, &r.Stores, &r.Genres,
			&r.FilterKind, &r.Assessment, &r.Rationale, &r.SessionType,
			&pubTime, &r.PublishedTimeText, &r.TimeSourceType,
			&r.TimeSourceURL, &r.TimeLookupURL,
			&r.CoverageRationale, &r.YouTubeAssessment, &r.ObservedYouTubeEvidence,
			&r.ExampleVideoURL, &r.YouTubeSearchURL,
			&priorityInt, &r.GameID, &r.MatchStatus, &r.MatchMethod,
			&r.ImportedAt,
		); err != nil {
			return nil, err
		}
		if pubTime.Valid {
			v := pubTime.Float64
			r.PublishedTimeHours = &v
		}
		if priorityInt.Valid {
			v := int(priorityInt.Int64)
			r.SourcePriority = &v
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// BasketCandidateRow is one reconciled catalog game and its independent filter
// memberships, with evidence preserved from the source screening rows.
type BasketCandidateRow struct {
	GameID                  string
	InShort                 bool
	InPickup                bool
	InYouTube               bool
	ShortRationale          string
	PickupRationale         string
	YouTubeRationale        string
	SessionType             string
	SourcePriority          *int
	PublishedTimeHours      *float64
	PublishedTimeText       string
	TimeSourceType          string
	TimeSourceURL           string
	TimeLookupURL           string
	YouTubeAssessment       string
	ObservedYouTubeEvidence string
	ExampleVideoURL         string
	YouTubeSearchURL        string
	SourceFile              string
	SourceLines             string
}

// ReplaceBasketCandidates rebuilds the derived candidate table.
func (s *Store) ReplaceBasketCandidates(rows []BasketCandidateRow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM basket_candidates`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
INSERT INTO basket_candidates (
    game_id, in_short, in_pickup, in_youtube,
    short_rationale, pickup_rationale, youtube_rationale,
    session_type, source_priority, published_time_hours, published_time_text,
    time_source_type, time_source_url, time_lookup_url,
    youtube_assessment, observed_youtube_evidence, example_video_url, youtube_search_url,
    source_file, source_lines, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, c := range rows {
		if _, err := stmt.Exec(
			c.GameID, c.InShort, c.InPickup, c.InYouTube,
			basketNullString(c.ShortRationale), basketNullString(c.PickupRationale), basketNullString(c.YouTubeRationale),
			basketNullString(c.SessionType), basketNullInt(c.SourcePriority),
			basketNullFloat(c.PublishedTimeHours), basketNullString(c.PublishedTimeText),
			basketNullString(c.TimeSourceType), basketNullString(c.TimeSourceURL), basketNullString(c.TimeLookupURL),
			basketNullString(c.YouTubeAssessment), basketNullString(c.ObservedYouTubeEvidence),
			basketNullString(c.ExampleVideoURL), basketNullString(c.YouTubeSearchURL),
			basketNullString(c.SourceFile), basketNullString(c.SourceLines),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ScreeningSummary is the staging tally shown on the basket page.
type ScreeningSummary struct {
	Rows       int
	Matched    int
	Ambiguous  int
	Unmatched  int
	Candidates int
}

func (s *Store) GetScreeningSummary() (ScreeningSummary, error) {
	var out ScreeningSummary
	if err := s.db.QueryRow(`
SELECT COUNT(*),
       COALESCE(SUM(CASE WHEN match_status = 'matched' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN match_status = 'ambiguous' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN match_status = 'unmatched' THEN 1 ELSE 0 END), 0)
FROM basket_screening_rows`).Scan(&out.Rows, &out.Matched, &out.Ambiguous, &out.Unmatched); err != nil {
		return out, err
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM basket_candidates`).Scan(&out.Candidates); err != nil {
		return out, err
	}
	return out, nil
}

// ── HLTB estimates ───────────────────────────────────────────────────────────

// HLTBEstimateRow is one HLTB entry reconciled against the catalog. Hours and
// poll counts are nullable pointers so a missing value is never stored as zero.
type HLTBEstimateRow struct {
	ID                  int64
	HLTBID              string
	Name                string
	ReleaseYear         string
	Developer           string
	Platform            string
	SourceURL           string
	SourceDate          string
	MainStoryHours      *float64
	MainPlusSidesHours  *float64
	CompletionistHours  *float64
	MainStoryPolled     *int
	MainPlusSidesPolled *int
	CompletionistPolled *int
	GameID              string
	MatchStatus         string
	MatchMethod         string
	MatchConfidence     string
}

// ExistingHLTBBindings returns already-matched HLTB id → game id mappings so a
// re-import prefers the stable id over title matching.
func (s *Store) ExistingHLTBBindings() (map[string]string, error) {
	rows, err := s.db.Query(`
SELECT DISTINCT hltb_id, game_id
FROM hltb_estimates
WHERE match_status = 'matched' AND game_id IS NOT NULL AND hltb_id != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var hltbID, gameID string
		if err := rows.Scan(&hltbID, &gameID); err != nil {
			return nil, err
		}
		if _, exists := out[hltbID]; !exists {
			out[hltbID] = gameID
		}
	}
	return out, rows.Err()
}

// UpsertHLTBEstimates merges HLTB rows into the stored evidence. A row replaces
// any previous snapshot for the same HLTB id, and a matched row replaces previous
// matched snapshots for the same catalog game, while rows not in this batch are
// kept so delta imports preserve existing estimates.
func (s *Store) UpsertHLTBEstimates(rows []HLTBEstimateRow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	delHLTB, err := tx.Prepare(`DELETE FROM hltb_estimates WHERE hltb_id = ?`)
	if err != nil {
		return err
	}
	defer delHLTB.Close()
	delGame, err := tx.Prepare(`DELETE FROM hltb_estimates WHERE game_id = ? AND match_status = 'matched'`)
	if err != nil {
		return err
	}
	defer delGame.Close()

	seenHLTB := map[string]bool{}
	seenGame := map[string]bool{}
	for _, r := range rows {
		if r.HLTBID != "" && !seenHLTB[r.HLTBID] {
			seenHLTB[r.HLTBID] = true
			if _, err := delHLTB.Exec(r.HLTBID); err != nil {
				return err
			}
		}
		if r.MatchStatus == "matched" && r.GameID != "" && !seenGame[r.GameID] {
			seenGame[r.GameID] = true
			if _, err := delGame.Exec(r.GameID); err != nil {
				return err
			}
		}
	}

	stmt, err := tx.Prepare(`
INSERT INTO hltb_estimates (
    hltb_id, name, release_year, developer, platform, source_url, source_date,
    main_story_hours, main_plus_sides_hours, completionist_hours,
    main_story_polled, main_plus_sides_polled, completionist_polled,
    game_id, match_status, match_method, match_confidence, imported_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, r := range rows {
		var gameID any
		if r.GameID != "" {
			gameID = r.GameID
		}
		if _, err := stmt.Exec(
			r.HLTBID, r.Name, basketNullString(r.ReleaseYear), basketNullString(r.Developer),
			basketNullString(r.Platform), basketNullString(r.SourceURL), basketNullString(r.SourceDate),
			basketNullFloat(r.MainStoryHours), basketNullFloat(r.MainPlusSidesHours), basketNullFloat(r.CompletionistHours),
			basketNullInt(r.MainStoryPolled), basketNullInt(r.MainPlusSidesPolled), basketNullInt(r.CompletionistPolled),
			gameID, r.MatchStatus, basketNullString(r.MatchMethod), basketNullString(r.MatchConfidence),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListMatchedHLTBForExport returns matched HLTB rows in the CSV import shape.
func (s *Store) ListMatchedHLTBForExport() ([]HLTBEstimateRow, error) {
	rows, err := s.db.Query(`
SELECT hltb_id, name, COALESCE(release_year, ''), COALESCE(developer, ''),
       COALESCE(platform, ''), COALESCE(source_url, ''), COALESCE(source_date, ''),
       main_story_hours, main_plus_sides_hours, completionist_hours,
       main_story_polled, main_plus_sides_polled, completionist_polled,
       COALESCE(game_id, ''), match_status, COALESCE(match_method, ''), COALESCE(match_confidence, '')
FROM hltb_estimates
WHERE match_status = 'matched'
ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HLTBEstimateRow
	for rows.Next() {
		var r HLTBEstimateRow
		var ms, mps, comp sql.NullFloat64
		var msp, mpsp, cp sql.NullInt64
		if err := rows.Scan(&r.HLTBID, &r.Name, &r.ReleaseYear, &r.Developer,
			&r.Platform, &r.SourceURL, &r.SourceDate,
			&ms, &mps, &comp, &msp, &mpsp, &cp,
			&r.GameID, &r.MatchStatus, &r.MatchMethod, &r.MatchConfidence); err != nil {
			return nil, err
		}
		if ms.Valid {
			v := ms.Float64
			r.MainStoryHours = &v
		}
		if mps.Valid {
			v := mps.Float64
			r.MainPlusSidesHours = &v
		}
		if comp.Valid {
			v := comp.Float64
			r.CompletionistHours = &v
		}
		if msp.Valid {
			v := int(msp.Int64)
			r.MainStoryPolled = &v
		}
		if mpsp.Valid {
			v := int(mpsp.Int64)
			r.MainPlusSidesPolled = &v
		}
		if cp.Valid {
			v := int(cp.Int64)
			r.CompletionistPolled = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// HLTBSummary is the duration / match coverage shown on the basket page.
type HLTBSummary struct {
	TotalRows     int
	MatchedRows   int
	MatchedGames  int
	Ambiguous     int
	Unmatched     int
	WithMainStory int
	Under5        int
	Under10       int
	Over10        int
	SourceDate    string
}

func (s *Store) GetHLTBSummary() (HLTBSummary, error) {
	var out HLTBSummary
	if err := s.db.QueryRow(`
SELECT COUNT(*),
       COALESCE(SUM(CASE WHEN match_status = 'matched' THEN 1 ELSE 0 END), 0),
       COUNT(DISTINCT CASE WHEN match_status = 'matched' THEN game_id END),
       COALESCE(SUM(CASE WHEN match_status = 'ambiguous' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN match_status = 'unmatched' THEN 1 ELSE 0 END), 0),
       COUNT(DISTINCT CASE WHEN match_status = 'matched' AND main_story_hours IS NOT NULL THEN game_id END),
       COUNT(DISTINCT CASE WHEN match_status = 'matched' AND main_story_hours IS NOT NULL AND main_story_hours <= 5 THEN game_id END),
       COUNT(DISTINCT CASE WHEN match_status = 'matched' AND main_story_hours IS NOT NULL AND main_story_hours <= 10 THEN game_id END),
       COUNT(DISTINCT CASE WHEN match_status = 'matched' AND main_story_hours IS NOT NULL AND main_story_hours > 10 THEN game_id END),
       COALESCE(MAX(source_date), '')
FROM hltb_estimates`).Scan(
		&out.TotalRows, &out.MatchedRows, &out.MatchedGames, &out.Ambiguous, &out.Unmatched,
		&out.WithMainStory, &out.Under5, &out.Under10, &out.Over10, &out.SourceDate,
	); err != nil {
		return out, err
	}
	return out, nil
}

// ── Basket items ─────────────────────────────────────────────────────────────

// BasketItem is the user's saved decision surface for one game.
type BasketItem struct {
	GameID              string
	Priority            int
	Status              string
	MentalDemand        string
	ContentPotential    string
	SessionMinutesMin   int
	SessionMinutesMax   int
	PlayStructure       string
	MechanicalDemand    string
	NarrativeInvestment string
	LearningCurve       string
	ResumeFriction      string
	Mood                string
	InputPreference     string
	RecordingIntent     string
	RecordingStatus     string
	ContentAngle        string
	Why                 string
	Notes               string
}

func (s *Store) GetBasketItem(gameID string) (*BasketItem, error) {
	var it BasketItem
	err := s.db.QueryRow(`
SELECT game_id, priority, status, mental_demand, content_potential,
       COALESCE(session_minutes_min, 0), COALESCE(session_minutes_max, 0),
       COALESCE(play_structure, ''), COALESCE(mechanical_demand, ''),
       COALESCE(narrative_investment, ''), COALESCE(learning_curve, ''),
       COALESCE(resume_friction, ''), COALESCE(mood, ''), COALESCE(input_preference, ''),
       recording_intent, recording_status, COALESCE(content_angle, ''),
       COALESCE(why, ''), COALESCE(notes, '')
FROM basket_items WHERE game_id = ?`, gameID).Scan(
		&it.GameID, &it.Priority, &it.Status, &it.MentalDemand, &it.ContentPotential,
		&it.SessionMinutesMin, &it.SessionMinutesMax,
		&it.PlayStructure, &it.MechanicalDemand, &it.NarrativeInvestment, &it.LearningCurve,
		&it.ResumeFriction, &it.Mood, &it.InputPreference,
		&it.RecordingIntent, &it.RecordingStatus, &it.ContentAngle,
		&it.Why, &it.Notes,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

func (s *Store) UpsertBasketItem(it BasketItem) error {
	var minMins, maxMins any
	if it.SessionMinutesMin > 0 {
		minMins = it.SessionMinutesMin
	}
	if it.SessionMinutesMax > 0 {
		maxMins = it.SessionMinutesMax
	}
	_, err := s.db.Exec(`
INSERT INTO basket_items (
    game_id, priority, status, mental_demand, content_potential,
    session_minutes_min, session_minutes_max, play_structure, mechanical_demand,
    narrative_investment, learning_curve, resume_friction, mood, input_preference,
    recording_intent, recording_status, content_angle, why, notes, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(game_id) DO UPDATE SET
    priority = excluded.priority,
    status = excluded.status,
    mental_demand = excluded.mental_demand,
    content_potential = excluded.content_potential,
    session_minutes_min = excluded.session_minutes_min,
    session_minutes_max = excluded.session_minutes_max,
    play_structure = excluded.play_structure,
    mechanical_demand = excluded.mechanical_demand,
    narrative_investment = excluded.narrative_investment,
    learning_curve = excluded.learning_curve,
    resume_friction = excluded.resume_friction,
    mood = excluded.mood,
    input_preference = excluded.input_preference,
    recording_intent = excluded.recording_intent,
    recording_status = excluded.recording_status,
    content_angle = excluded.content_angle,
    why = excluded.why,
    notes = excluded.notes,
    updated_at = CURRENT_TIMESTAMP`,
		it.GameID, it.Priority, it.Status, it.MentalDemand, it.ContentPotential,
		minMins, maxMins, basketNullString(it.PlayStructure), basketNullString(it.MechanicalDemand),
		basketNullString(it.NarrativeInvestment), basketNullString(it.LearningCurve),
		basketNullString(it.ResumeFriction), basketNullString(it.Mood), basketNullString(it.InputPreference),
		it.RecordingIntent, it.RecordingStatus, basketNullString(it.ContentAngle),
		basketNullString(it.Why), basketNullString(it.Notes),
	)
	return err
}

func (s *Store) RemoveBasketItem(gameID string) error {
	_, err := s.db.Exec(`DELETE FROM basket_items WHERE game_id = ?`, gameID)
	return err
}

// BasketGameRow is the joined catalog + screening + basket item + HLTB view
// used by the basket page and the game-detail card.
type BasketGameRow struct {
	ID                string
	Title             string
	SortTitle         string
	Developer         string
	Publisher         string
	ShortDescription  string
	Description       string
	ReleaseYear       string
	ArtworkRaw        sql.NullString
	Windows           bool
	Mac               bool
	Linux             bool
	Installed         bool
	SteamDeckVerified string
	PlayStatus        string
	GenresRaw         string
	StoresRaw         string

	HasCandidate            bool
	InShort                 bool
	InPickup                bool
	InYouTube               bool
	ShortRationale          string
	PickupRationale         string
	YouTubeRationale        string
	SessionType             string
	SourcePriority          int
	PublishedTimeHours      float64
	PublishedTimeText       string
	TimeSourceType          string
	TimeSourceURL           string
	TimeLookupURL           string
	YouTubeAssessment       string
	ObservedYouTubeEvidence string
	ExampleVideoURL         string
	YouTubeSearchURL        string
	SourceFile              string
	SourceLines             string

	InBasket            bool
	Priority            int
	Status              string
	MentalDemand        string
	ContentPotential    string
	SessionMinutesMin   int
	SessionMinutesMax   int
	PlayStructure       string
	MechanicalDemand    string
	NarrativeInvestment string
	LearningCurve       string
	ResumeFriction      string
	Mood                string
	InputPreference     string
	RecordingIntent     string
	RecordingStatus     string
	ContentAngle        string
	Why                 string
	Notes               string

	HasHLTB             bool
	HLTBID              string
	HLTBName            string
	HLTBPlatform        string
	HLTBSourceURL       string
	HLTBSourceDate      string
	HLTBMatchMethod     string
	HLTBMatchConfidence string
	MainStoryHours      float64
	MainPlusSidesHours  float64
	CompletionistHours  float64
	MainStoryPolled     int
	MainPlusSidesPolled int
	CompletionistPolled int
}

func (g BasketGameRow) Artwork() Artwork { return ParseArtwork(g.ArtworkRaw) }

func splitBasketCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (g BasketGameRow) Genres() []string { return splitBasketCSV(g.GenresRaw) }
func (g BasketGameRow) Stores() []string { return splitBasketCSV(g.StoresRaw) }

const basketGameSelect = `
SELECT
    g.id, g.title, g.sort_title,
    COALESCE(g.developer, ''), COALESCE(g.publisher, ''),
    COALESCE(g.short_description, ''), COALESCE(g.description, ''),
    COALESCE(strftime('%Y', g.release_date), ''),
    g.artwork, g.windows, g.mac, g.linux, g.is_installed,
    COALESCE(g.steam_deck_verified, ''), COALESCE(g.play_status, ''),
    COALESCE((SELECT GROUP_CONCAT(genre ORDER BY genre) FROM game_genres WHERE game_id = g.id), ''),
    COALESCE((SELECT GROUP_CONCAT(store ORDER BY store) FROM game_stores WHERE game_id = g.id AND owned = 1), ''),
    c.game_id IS NOT NULL,
    COALESCE(c.in_short, 0), COALESCE(c.in_pickup, 0), COALESCE(c.in_youtube, 0),
    COALESCE(c.short_rationale, ''), COALESCE(c.pickup_rationale, ''), COALESCE(c.youtube_rationale, ''),
    COALESCE(c.session_type, ''), COALESCE(c.source_priority, 0),
    COALESCE(c.published_time_hours, 0), COALESCE(c.published_time_text, ''),
    COALESCE(c.time_source_type, ''), COALESCE(c.time_source_url, ''), COALESCE(c.time_lookup_url, ''),
    COALESCE(c.youtube_assessment, ''), COALESCE(c.observed_youtube_evidence, ''),
    COALESCE(c.example_video_url, ''), COALESCE(c.youtube_search_url, ''),
    COALESCE(c.source_file, ''), COALESCE(c.source_lines, ''),
    bi.game_id IS NOT NULL,
    COALESCE(bi.priority, 0), COALESCE(bi.status, 'queued'),
    COALESCE(bi.mental_demand, 'unknown'), COALESCE(bi.content_potential, 'unknown'),
    COALESCE(bi.session_minutes_min, 0), COALESCE(bi.session_minutes_max, 0),
    COALESCE(bi.play_structure, ''), COALESCE(bi.mechanical_demand, ''),
    COALESCE(bi.narrative_investment, ''), COALESCE(bi.learning_curve, ''),
    COALESCE(bi.resume_friction, ''), COALESCE(bi.mood, ''), COALESCE(bi.input_preference, ''),
    COALESCE(bi.recording_intent, 'none'), COALESCE(bi.recording_status, 'unrecorded'),
    COALESCE(bi.content_angle, ''), COALESCE(bi.why, ''), COALESCE(bi.notes, ''),
    h.id IS NOT NULL,
    COALESCE(h.hltb_id, ''), COALESCE(h.name, ''), COALESCE(h.platform, ''),
    COALESCE(h.source_url, ''), COALESCE(h.source_date, ''),
    COALESCE(h.match_method, ''), COALESCE(h.match_confidence, ''),
    COALESCE(h.main_story_hours, 0), COALESCE(h.main_plus_sides_hours, 0), COALESCE(h.completionist_hours, 0),
    COALESCE(h.main_story_polled, 0), COALESCE(h.main_plus_sides_polled, 0), COALESCE(h.completionist_polled, 0)
FROM games g
LEFT JOIN basket_candidates c ON c.game_id = g.id
LEFT JOIN basket_items bi ON bi.game_id = g.id
LEFT JOIN hltb_estimates h ON h.id = (
    SELECT h2.id FROM hltb_estimates h2
    WHERE h2.game_id = g.id AND h2.match_status = 'matched'
    ORDER BY CASE WHEN upper(COALESCE(h2.platform, '')) LIKE '%PC%' THEN 0 ELSE 1 END, h2.id
    LIMIT 1
)`

func scanBasketGameRow(scanner interface{ Scan(dest ...any) error }) (BasketGameRow, error) {
	var r BasketGameRow
	err := scanner.Scan(
		&r.ID, &r.Title, &r.SortTitle,
		&r.Developer, &r.Publisher, &r.ShortDescription, &r.Description,
		&r.ReleaseYear, &r.ArtworkRaw, &r.Windows, &r.Mac, &r.Linux, &r.Installed,
		&r.SteamDeckVerified, &r.PlayStatus, &r.GenresRaw, &r.StoresRaw,
		&r.HasCandidate, &r.InShort, &r.InPickup, &r.InYouTube,
		&r.ShortRationale, &r.PickupRationale, &r.YouTubeRationale,
		&r.SessionType, &r.SourcePriority, &r.PublishedTimeHours, &r.PublishedTimeText,
		&r.TimeSourceType, &r.TimeSourceURL, &r.TimeLookupURL,
		&r.YouTubeAssessment, &r.ObservedYouTubeEvidence, &r.ExampleVideoURL, &r.YouTubeSearchURL,
		&r.SourceFile, &r.SourceLines,
		&r.InBasket, &r.Priority, &r.Status, &r.MentalDemand, &r.ContentPotential,
		&r.SessionMinutesMin, &r.SessionMinutesMax, &r.PlayStructure, &r.MechanicalDemand,
		&r.NarrativeInvestment, &r.LearningCurve, &r.ResumeFriction, &r.Mood, &r.InputPreference,
		&r.RecordingIntent, &r.RecordingStatus, &r.ContentAngle, &r.Why, &r.Notes,
		&r.HasHLTB, &r.HLTBID, &r.HLTBName, &r.HLTBPlatform,
		&r.HLTBSourceURL, &r.HLTBSourceDate, &r.HLTBMatchMethod, &r.HLTBMatchConfidence,
		&r.MainStoryHours, &r.MainPlusSidesHours, &r.CompletionistHours,
		&r.MainStoryPolled, &r.MainPlusSidesPolled, &r.CompletionistPolled,
	)
	return r, err
}

// ListBasketPool returns every game that is screened, in the basket, or has an
// HLTB estimate. The pool is intentionally small enough to filter/rank in Go.
func (s *Store) ListBasketPool() ([]BasketGameRow, error) {
	rows, err := s.db.Query(basketGameSelect + `
WHERE g.is_hidden = 0 AND g.parent_id IS NULL
  AND (c.game_id IS NOT NULL OR bi.game_id IS NOT NULL OR h.id IS NOT NULL)
ORDER BY g.sort_title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []BasketGameRow
	for rows.Next() {
		r, err := scanBasketGameRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// GetBasketGame returns the basket/time view for one game, or nil if none.
func (s *Store) GetBasketGame(gameID string) (*BasketGameRow, error) {
	row := s.db.QueryRow(basketGameSelect+` WHERE g.id = ?`, gameID)
	r, err := scanBasketGameRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}
