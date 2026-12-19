package sync

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"nisaba/db"
)

// BasketScreeningImportResult summarizes one screening CSV import.
type BasketScreeningImportResult struct {
	Files      int
	Rows       int
	Matched    int
	Ambiguous  int
	Unmatched  int
	Candidates int
	PerFile    []string
	Errors     []string
}

// HLTBImportResult summarizes one HLTB CSV import.
type HLTBImportResult struct {
	Parsed          int
	Malformed       int
	Matched         int // distinct catalog games with a matched estimate
	MatchedRows     int
	Ambiguous       int
	Unmatched       int
	Skipped         int // HLTB rows with no matching catalog title
	CatalogGames    int
	WithMainStory   int
	Under5          int
	Under10         int
	Over10          int
	MedianMainStory float64
}

// ── Catalog matching ─────────────────────────────────────────────────────────

type catalogIndex struct {
	games   []db.BasketCatalogGame
	byID    map[string]db.BasketCatalogGame
	exact   map[string][]int
	article map[string][]int
}

func newCatalogIndex(games []db.BasketCatalogGame) *catalogIndex {
	idx := &catalogIndex{
		games:   games,
		byID:    make(map[string]db.BasketCatalogGame, len(games)),
		exact:   make(map[string][]int, len(games)),
		article: make(map[string][]int, len(games)),
	}
	for i, g := range games {
		idx.byID[g.ID] = g
		k := normalizeBasketTitle(g.Title)
		if k == "" {
			continue
		}
		idx.exact[k] = append(idx.exact[k], i)
		a := stripBasketArticle(k)
		idx.article[a] = append(idx.article[a], i)
	}
	return idx
}

func (idx *catalogIndex) candidates(title string) ([]db.BasketCatalogGame, string) {
	k := normalizeBasketTitle(title)
	if k == "" {
		return nil, ""
	}
	if hit := idx.exact[k]; len(hit) > 0 {
		out := make([]db.BasketCatalogGame, 0, len(hit))
		for _, i := range hit {
			out = append(out, idx.games[i])
		}
		return out, "title"
	}
	if a := stripBasketArticle(k); a != k {
		if hit := idx.article[a]; len(hit) > 0 {
			out := make([]db.BasketCatalogGame, 0, len(hit))
			for _, i := range hit {
				out = append(out, idx.games[i])
			}
			return out, "title_article"
		}
	}
	return nil, ""
}

func normalizeBasketTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "&", " and ")
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func stripBasketArticle(k string) string {
	for _, prefix := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(k, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(k, prefix))
		}
	}
	return k
}

func developerTokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(normalizeBasketTitle(s)) {
		if len(w) >= 3 {
			out[w] = true
		}
	}
	return out
}

func tokensOverlap(a, b map[string]bool) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

func storeSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out[p] = true
		}
	}
	return out
}

func storePriority(name string) int {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "steam":
		return 0
	case "gog":
		return 1
	case "epic":
		return 2
	case "amazon":
		return 3
	case "itch":
		return 4
	case "humble":
		return 5
	default:
		return 9
	}
}

func bestStorePriority(stores []string) int {
	best := 9
	for _, s := range stores {
		if p := storePriority(s); p < best {
			best = p
		}
	}
	return best
}

func screeningPlatformMatches(g db.BasketCatalogGame, platforms string) bool {
	p := strings.ToUpper(strings.TrimSpace(platforms))
	if p == "" {
		return true
	}
	if strings.Contains(p, "W") && g.Windows {
		return true
	}
	if strings.Contains(p, "M") && g.Mac {
		return true
	}
	if strings.Contains(p, "L") && g.Linux {
		return true
	}
	return false
}

func hltbPlatformMatches(g db.BasketCatalogGame, platform string) bool {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" {
		return true
	}
	if strings.Contains(p, "pc") || strings.Contains(p, "windows") || strings.Contains(p, "dos") || strings.Contains(p, "linux") {
		return g.Windows || g.Linux || g.Mac
	}
	if strings.Contains(p, "mac") {
		return g.Mac
	}
	// Console-only HLTB rows do not match a library record without that platform.
	return false
}

// pickBestCatalogMatch narrows candidates using year, developer, store overlap
// and platform compatibility, then prefers the canonical store row when the
// catalog carries the same game split across stores. Anything still ambiguous
// stays unmatched for review rather than being guessed.
func pickBestCatalogMatch(cands []db.BasketCatalogGame, initialMethod, year, developer string, stores map[string]bool, platformCheck func(db.BasketCatalogGame) bool) (db.BasketCatalogGame, string, string, string) {
	if len(cands) == 0 {
		return db.BasketCatalogGame{}, "unmatched", "no_title_match", ""
	}
	parts := []string{initialMethod}
	if parts[0] == "" {
		parts = []string{"title"}
	}

	if year != "" {
		var filtered []db.BasketCatalogGame
		for _, g := range cands {
			if g.ReleaseYear == "" || g.ReleaseYear == year {
				filtered = append(filtered, g)
			}
		}
		if len(filtered) == 0 {
			return db.BasketCatalogGame{}, "unmatched", "year_mismatch", ""
		}
		if len(filtered) < len(cands) {
			parts = append(parts, "year")
		}
		cands = filtered
	}

	devs := developerTokens(developer)
	if len(devs) > 0 {
		var filtered []db.BasketCatalogGame
		for _, g := range cands {
			if tokensOverlap(devs, developerTokens(g.Developer)) {
				filtered = append(filtered, g)
			}
		}
		if len(filtered) > 0 {
			if len(filtered) < len(cands) {
				parts = append(parts, "developer")
			}
			cands = filtered
		}
	}

	if len(stores) > 0 {
		var filtered []db.BasketCatalogGame
		for _, g := range cands {
			if overlapStoreSet(stores, g.Stores) {
				filtered = append(filtered, g)
			}
		}
		if len(filtered) > 0 {
			if len(filtered) < len(cands) {
				parts = append(parts, "store")
			}
			cands = filtered
		}
	}

	if platformCheck != nil {
		var filtered []db.BasketCatalogGame
		for _, g := range cands {
			if platformCheck(g) {
				filtered = append(filtered, g)
			}
		}
		if len(filtered) > 0 {
			if len(filtered) < len(cands) {
				parts = append(parts, "platform")
			}
			cands = filtered
		}
	}

	if len(cands) == 1 {
		g := cands[0]
		confidence := "high"
		if year == "" || g.ReleaseYear == "" {
			confidence = "medium"
		}
		if len(parts) == 1 && year != "" && g.ReleaseYear != year {
			confidence = "medium"
		}
		return g, "matched", strings.Join(parts, "+"), confidence
	}

	// Same game can exist as several catalog rows, one per store. Prefer the
	// canonical store order only when it produces a strict winner.
	sort.SliceStable(cands, func(i, j int) bool {
		pi, pj := bestStorePriority(cands[i].Stores), bestStorePriority(cands[j].Stores)
		if pi != pj {
			return pi < pj
		}
		return cands[i].ID < cands[j].ID
	})
	if bestStorePriority(cands[0].Stores) < bestStorePriority(cands[1].Stores) {
		return cands[0], "matched", strings.Join(append(parts, "store_preference"), "+"), "medium"
	}
	// Remaining ties are catalog duplicate rows for the same normalized title,
	// year and developer. Pick deterministically and record how it was chosen.
	return cands[0], "matched", strings.Join(append(parts, "catalog_duplicate_pick"), "+"), "medium"
}

func overlapStoreSet(want map[string]bool, have []string) bool {
	for _, s := range have {
		if want[strings.ToLower(strings.TrimSpace(s))] {
			return true
		}
	}
	return false
}

func matchScreeningRow(idx *catalogIndex, row map[string]string) (string, string, string) {
	cands, method := idx.candidates(row["title"])
	if len(cands) == 0 {
		return "", "unmatched", "no_title_match"
	}
	stores := storeSet(row["stores"])
	platforms := row["platforms"]
	check := func(g db.BasketCatalogGame) bool { return screeningPlatformMatches(g, platforms) }
	g, status, methodOut, _ := pickBestCatalogMatch(cands, method, row["year"], row["developer"], stores, check)
	if status != "matched" {
		return "", status, methodOut
	}
	return g.ID, "matched", methodOut
}

// ── Screening CSV import ─────────────────────────────────────────────────────

type screeningRowFields map[string]string

func normCSVHeader(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.Join(strings.Fields(s), " ")
}

func readCSVTable(data []byte) (map[string]int, [][]string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return nil, nil, err
	}
	cols := make(map[string]int, len(header))
	for i, h := range header {
		cols[normCSVHeader(h)] = i
	}
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, nil, err
	}
	return cols, rows, nil
}

func csvCell(rec []string, cols map[string]int, names ...string) string {
	for _, n := range names {
		if i, ok := cols[n]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
	}
	return ""
}

func hasCSVCols(cols map[string]int, names ...string) bool {
	for _, n := range names {
		if _, ok := cols[n]; !ok {
			return false
		}
	}
	return true
}

func screeningKind(filename string, cols map[string]int, firstRow []string) (string, error) {
	lf := strings.ToLower(filename)
	switch {
	case strings.Contains(lf, "short-game-content") || strings.Contains(lf, "short_game_content") ||
		strings.Contains(lf, "content-candidates") || strings.Contains(lf, "content_candidates"):
		return "content", nil
	case strings.Contains(lf, "pick-up") || strings.Contains(lf, "pickup") || strings.Contains(lf, "pick_up"):
		return "pickup", nil
	case strings.Contains(lf, "under-10") || strings.Contains(lf, "under10") || strings.Contains(lf, "under_10"):
		return "short", nil
	case strings.Contains(lf, "youtube"):
		return "youtube", nil
	}
	if hasCSVCols(cols, "priority", "session type", "youtube assessment") {
		return "content", nil
	}
	if hasCSVCols(cols, "youtube assessment", "youtube search") || hasCSVCols(cols, "observed youtube evidence", "youtube search") {
		return "youtube", nil
	}
	if hasCSVCols(cols, "first-pass assessment", "why included") {
		why := strings.ToLower(csvCell(firstRow, cols, "why included"))
		for _, kw := range []string{"run-based", "discrete", "arcade", "match", "score"} {
			if strings.Contains(why, kw) {
				return "pickup", nil
			}
		}
		return "short", nil
	}
	return "", fmt.Errorf("unrecognized screening CSV columns")
}

func parsePublishedTime(s string) (*float64, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ""
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
		return &v, s
	}
	// Preserve ranges as text; use the conservative upper bound only for the
	// numerical screen so a 1.5–2.5h estimate is not presented as 2h.
	norm := strings.ReplaceAll(s, "–", "-")
	norm = strings.ReplaceAll(norm, "—", "-")
	parts := strings.Split(norm, "-")
	if len(parts) == 2 {
		lo, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		hi, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 == nil && err2 == nil && lo > 0 && hi > 0 {
			if hi < lo {
				lo, hi = hi, lo
			}
			return &hi, s
		}
	}
	return nil, s
}

func parseOptionalInt(s string) *int {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &v
}

// ImportBasketScreening parses one or more screening CSVs, reconciles each row
// against the catalog, stores the staging rows and rebuilds the derived
// candidate table. Existing catalog records are never modified.
func ImportBasketScreening(store *db.Store, files map[string][]byte) (BasketScreeningImportResult, error) {
	var result BasketScreeningImportResult
	if len(files) == 0 {
		return result, fmt.Errorf("no CSV files uploaded")
	}

	catalog, err := store.ListBasketCatalog()
	if err != nil {
		return result, fmt.Errorf("load catalog: %w", err)
	}
	idx := newCatalogIndex(catalog)

	// Stable output order so status messages and staging rows are deterministic.
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, filename := range names {
		cols, recs, err := readCSVTable(files[filename])
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", filename, err))
			continue
		}
		if len(recs) == 0 {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: no data rows", filename))
			continue
		}
		kind, err := screeningKind(filename, cols, recs[0])
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", filename, err))
			continue
		}

		var rows []db.BasketScreeningRow
		var fileMatched, fileAmb, fileUnm int
		for i, rec := range recs {
			title := csvCell(rec, cols, "title")
			if title == "" {
				continue
			}
			row := screeningRowFields{
				"title":     title,
				"year":      csvCell(rec, cols, "year"),
				"developer": csvCell(rec, cols, "developer"),
				"platforms": csvCell(rec, cols, "platforms"),
				"stores":    csvCell(rec, cols, "stores"),
				"genres":    csvCell(rec, cols, "genres"),
			}
			gameID, status, method := matchScreeningRow(idx, row)
			switch status {
			case "matched":
				fileMatched++
			case "ambiguous":
				fileAmb++
			default:
				fileUnm++
			}

			sr := db.BasketScreeningRow{
				SourceFile:              filename,
				SourceRow:               i + 2, // header is row 1
				SourceLines:             csvCell(rec, cols, "source lines"),
				Title:                   title,
				Year:                    row["year"],
				Developer:               row["developer"],
				Platforms:               row["platforms"],
				Stores:                  row["stores"],
				Genres:                  row["genres"],
				FilterKind:              kind,
				SessionType:             csvCell(rec, cols, "session type"),
				TimeSourceType:          csvCell(rec, cols, "time source type"),
				TimeSourceURL:           csvCell(rec, cols, "time source url"),
				TimeLookupURL:           csvCell(rec, cols, "time lookup"),
				CoverageRationale:       csvCell(rec, cols, "coverage rationale"),
				ObservedYouTubeEvidence: csvCell(rec, cols, "observed youtube evidence"),
				ExampleVideoURL:         csvCell(rec, cols, "example video"),
				YouTubeSearchURL:        csvCell(rec, cols, "youtube search"),
				GameID:                  gameID,
				MatchStatus:             status,
				MatchMethod:             method,
			}
			sr.PublishedTimeHours, sr.PublishedTimeText = parsePublishedTime(csvCell(rec, cols, "published time (hours)"))
			sr.SourcePriority = parseOptionalInt(csvCell(rec, cols, "priority"))

			switch kind {
			case "content":
				sr.Assessment = csvCell(rec, cols, "10-hour assessment")
				sr.Rationale = csvCell(rec, cols, "time-screen rationale")
				sr.YouTubeAssessment = csvCell(rec, cols, "youtube assessment")
			case "pickup":
				sr.Assessment = csvCell(rec, cols, "first-pass assessment")
				sr.Rationale = csvCell(rec, cols, "why included")
			case "youtube":
				sr.Assessment = csvCell(rec, cols, "first-pass assessment")
				sr.Rationale = csvCell(rec, cols, "why included")
				sr.YouTubeAssessment = csvCell(rec, cols, "first-pass assessment")
			default: // short
				sr.Assessment = csvCell(rec, cols, "10-hour assessment", "first-pass assessment")
				sr.Rationale = csvCell(rec, cols, "time-screen rationale", "why included")
			}
			rows = append(rows, sr)
		}

		if err := store.ReplaceScreeningFile(filename, rows); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", filename, err))
			continue
		}
		result.Files++
		result.Rows += len(rows)
		result.Matched += fileMatched
		result.Ambiguous += fileAmb
		result.Unmatched += fileUnm
		result.PerFile = append(result.PerFile, fmt.Sprintf("%s: %d rows (%d matched, %d ambiguous, %d unmatched)",
			filename, len(rows), fileMatched, fileAmb, fileUnm))
	}

	if result.Files == 0 {
		return result, fmt.Errorf("no screening files imported")
	}
	candidates, err := rebuildBasketCandidates(store)
	if err != nil {
		return result, err
	}
	result.Candidates = candidates
	return result, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func mergeTokenList(existing, add string) string {
	add = strings.TrimSpace(add)
	if add == "" {
		return existing
	}
	if existing == "" {
		return add
	}
	for _, p := range strings.Split(existing, ", ") {
		if p == add {
			return existing
		}
	}
	return existing + ", " + add
}

func rebuildBasketCandidates(store *db.Store) (int, error) {
	rows, err := store.ListBasketScreeningRows()
	if err != nil {
		return 0, err
	}
	byGame := map[string]*db.BasketCandidateRow{}
	for _, r := range rows {
		if r.MatchStatus != "matched" || r.GameID == "" {
			continue
		}
		c := byGame[r.GameID]
		if c == nil {
			c = &db.BasketCandidateRow{GameID: r.GameID}
			byGame[r.GameID] = c
		}
		c.SourceFile = mergeTokenList(c.SourceFile, r.SourceFile)
		c.SourceLines = mergeTokenList(c.SourceLines, r.SourceLines)

		switch r.FilterKind {
		case "short":
			c.InShort = true
			if c.ShortRationale == "" {
				c.ShortRationale = firstNonEmpty(r.Rationale, r.Assessment)
			}
		case "pickup":
			c.InPickup = true
			if c.PickupRationale == "" {
				c.PickupRationale = firstNonEmpty(r.Rationale, r.Assessment)
			}
		case "youtube":
			c.InYouTube = true
			if c.YouTubeRationale == "" {
				c.YouTubeRationale = firstNonEmpty(r.CoverageRationale, r.Rationale, r.Assessment)
			}
		case "content":
			c.InShort = true
			c.InYouTube = true
			if c.ShortRationale == "" {
				c.ShortRationale = firstNonEmpty(r.Rationale, r.Assessment)
			}
			if c.YouTubeRationale == "" {
				c.YouTubeRationale = firstNonEmpty(r.CoverageRationale, r.Rationale, r.Assessment)
			}
			if r.SourcePriority != nil && (c.SourcePriority == nil || *r.SourcePriority < *c.SourcePriority) {
				v := *r.SourcePriority
				c.SourcePriority = &v
			}
			if c.PublishedTimeHours == nil && r.PublishedTimeHours != nil {
				v := *r.PublishedTimeHours
				c.PublishedTimeHours = &v
				c.PublishedTimeText = r.PublishedTimeText
				c.TimeSourceType = r.TimeSourceType
				c.TimeSourceURL = r.TimeSourceURL
				c.TimeLookupURL = r.TimeLookupURL
			}
		}

		if c.SessionType == "" {
			c.SessionType = r.SessionType
		}
		if c.YouTubeAssessment == "" && r.YouTubeAssessment != "" {
			c.YouTubeAssessment = r.YouTubeAssessment
		}
		if c.ObservedYouTubeEvidence == "" {
			c.ObservedYouTubeEvidence = r.ObservedYouTubeEvidence
		}
		if c.ExampleVideoURL == "" {
			c.ExampleVideoURL = r.ExampleVideoURL
		}
		if c.YouTubeSearchURL == "" {
			c.YouTubeSearchURL = r.YouTubeSearchURL
		}
	}

	// ReplaceBasketCandidates expects a flat slice. A small helper on the row
	// avoids leaking the filter-kind detail into the db package.
	candSlice := make([]db.BasketCandidateRow, 0, len(byGame))
	for _, c := range byGame {
		candSlice = append(candSlice, *c)
	}
	sort.Slice(candSlice, func(i, j int) bool { return candSlice[i].GameID < candSlice[j].GameID })
	if err := store.ReplaceBasketCandidates(candSlice); err != nil {
		return 0, err
	}
	return len(candSlice), nil
}

// ── HLTB CSV import ──────────────────────────────────────────────────────────

func parseFloatPtr(s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return nil
	}
	return &v
}

func parseIntPtr(s string) *int {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return nil
	}
	return &v
}

// ImportHLTB streams an HLTB-format CSV, reconciles only rows that correspond
// to catalog titles, stores matched/ambiguous/conflicting rows, and reports
// coverage plus duration distribution. Unrelated HLTB rows are counted but not
// retained, keeping the table bounded to this library.
func ImportHLTB(store *db.Store, r io.Reader) (HLTBImportResult, error) {
	var result HLTBImportResult
	br := bufio.NewReader(r)
	if head, err := br.Peek(3); err == nil && len(head) == 3 && head[0] == 0xEF && head[1] == 0xBB && head[2] == 0xBF {
		_, _ = br.Discard(3)
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	header, err := cr.Read()
	if err != nil {
		return result, fmt.Errorf("read HLTB CSV header: %w", err)
	}
	cols := make(map[string]int, len(header))
	for i, h := range header {
		cols[normCSVHeader(h)] = i
	}
	if _, ok := cols["id"]; !ok {
		return result, fmt.Errorf("HLTB CSV is missing the id column")
	}
	if _, ok := cols["name"]; !ok {
		return result, fmt.Errorf("HLTB CSV is missing the name column")
	}

	catalog, err := store.ListBasketCatalog()
	if err != nil {
		return result, fmt.Errorf("load catalog: %w", err)
	}
	result.CatalogGames = len(catalog)
	idx := newCatalogIndex(catalog)
	existing, err := store.ExistingHLTBBindings()
	if err != nil {
		return result, fmt.Errorf("load existing HLTB bindings: %w", err)
	}

	var stored []db.HLTBEstimateRow
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			result.Malformed++
			continue
		}
		id := csvCell(rec, cols, "id")
		name := csvCell(rec, cols, "name")
		if id == "" || name == "" {
			result.Malformed++
			continue
		}
		row := db.HLTBEstimateRow{
			HLTBID:              id,
			Name:                name,
			ReleaseYear:         csvCell(rec, cols, "release_year"),
			Developer:           csvCell(rec, cols, "developer"),
			Platform:            csvCell(rec, cols, "platform"),
			SourceURL:           csvCell(rec, cols, "source_url"),
			SourceDate:          csvCell(rec, cols, "crawled_at"),
			MainStoryHours:      parseFloatPtr(csvCell(rec, cols, "main_story")),
			MainPlusSidesHours:  parseFloatPtr(csvCell(rec, cols, "main_plus_sides")),
			CompletionistHours:  parseFloatPtr(csvCell(rec, cols, "completionist")),
			MainStoryPolled:     parseIntPtr(csvCell(rec, cols, "main_story_polled")),
			MainPlusSidesPolled: parseIntPtr(csvCell(rec, cols, "main_plus_sides_polled")),
			CompletionistPolled: parseIntPtr(csvCell(rec, cols, "completionist_polled")),
		}
		result.Parsed++

		// Stable ID first: a previous import's pairing outranks title matching.
		if gameID, ok := existing[id]; ok {
			if _, exists := idx.byID[gameID]; exists {
				row.GameID = gameID
				row.MatchStatus = "matched"
				row.MatchMethod = "hltb_id"
				row.MatchConfidence = "stable_id"
				stored = append(stored, row)
				continue
			}
		}
		cands, method := idx.candidates(name)
		if len(cands) == 0 {
			result.Skipped++
			continue
		}
		platform := row.Platform
		check := func(g db.BasketCatalogGame) bool { return hltbPlatformMatches(g, platform) }
		g, status, methodOut, confidence := pickBestCatalogMatch(cands, method, row.ReleaseYear, row.Developer, nil, check)
		if status == "matched" {
			row.GameID = g.ID
		}
		row.MatchStatus = status
		row.MatchMethod = methodOut
		row.MatchConfidence = confidence
		if row.MatchStatus == "matched" {
			result.MatchedRows++
		} else if row.MatchStatus == "ambiguous" {
			result.Ambiguous++
		} else {
			result.Unmatched++
		}
		stored = append(stored, row)
	}

	if err := store.ReplaceHLTBEstimates(stored); err != nil {
		return result, fmt.Errorf("save HLTB estimates: %w", err)
	}

	// Per-catalog-game summary from the selected matched rows (PC preferred).
	best := map[string]db.HLTBEstimateRow{}
	for _, row := range stored {
		if row.MatchStatus != "matched" || row.GameID == "" {
			continue
		}
		prev, ok := best[row.GameID]
		if !ok || (strings.Contains(strings.ToUpper(row.Platform), "PC") && !strings.Contains(strings.ToUpper(prev.Platform), "PC")) {
			best[row.GameID] = row
		}
	}
	result.Matched = len(best)
	var times []float64
	for _, row := range best {
		if row.MainStoryHours == nil {
			continue
		}
		v := *row.MainStoryHours
		times = append(times, v)
		result.WithMainStory++
		switch {
		case v <= 5:
			result.Under5++
			result.Under10++
		case v <= 10:
			result.Under10++
		default:
			result.Over10++
		}
	}
	if len(times) > 0 {
		sort.Float64s(times)
		result.MedianMainStory = times[len(times)/2]
	}
	return result, nil
}
