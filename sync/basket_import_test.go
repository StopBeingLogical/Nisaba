package sync

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"nisaba/db"
)

func newBasketTestStore(t *testing.T) *db.Store {
	t.Helper()
	schema, err := os.ReadFile("../schema.sql")
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	sqlDB, err := sql.Open("sqlite", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	sqlDB.SetMaxOpenConns(1)
	if _, err := sqlDB.Exec(string(schema)); err != nil {
		t.Fatalf("exec schema: %v", err)
	}
	store := db.New(sqlDB)
	insert := func(id, title, dev, date string) {
		if _, err := sqlDB.Exec(`INSERT INTO games (id,title,sort_title,developer,release_date,windows,mac,linux,artwork,enrichment_status)
			VALUES (?, ?, ?, ?, ?, 1, 0, 0, '{}', 'matched')`, id, title, title, dev, date); err != nil {
			t.Fatalf("insert game %s: %v", id, err)
		}
	}
	insert("alpha", "Alpha", "Dev One", "2020-01-01")
	insert("beta", "Beta", "Dev Two", "2021-01-01")
	insert("dup-steam", "Duplicate", "Same Dev", "2020-05-05")
	insert("dup-gog", "Duplicate", "Same Dev", "2020-05-05")
	for _, link := range [][3]string{
		{"alpha", "steam", "100"},
		{"beta", "gog", "200"},
		{"dup-steam", "steam", "300"},
		{"dup-gog", "gog", "400"},
	} {
		if err := store.UpsertGameStoreLink(link[0], link[1], link[2], ""); err != nil {
			t.Fatalf("store link: %v", err)
		}
	}
	return store
}

func TestImportBasketScreening(t *testing.T) {
	store := newBasketTestStore(t)

	pickup := "\ufeffTitle,Year,Developer,Platforms,Stores,Genres,First-pass assessment,Why included,Source lines\r\n" +
		"Alpha,2020,Dev One,W,steam,Indie,High likelihood,Run-based / roguelike / survivor / deckbuilding loop,10\r\n" +
		"Duplicate,2020,Same Dev,W,\"steam, gog\",Action,Likely,Discrete score run, race, fight or arcade stage,20\r\n"
	content := "\ufeffPriority,Title,Year,Developer,Platforms,Stores,Genres,10-hour assessment,Session type,Time-screen rationale,Published time (hours),Time source type,Time source URL,Time lookup,YouTube assessment,Coverage rationale,Observed YouTube evidence,Example video,YouTube search,Source lines\r\n" +
		"1,Beta,2021,Dev Two,W,gog,Adventure,High likelihood,Finite campaign / story / puzzle candidate,Short campaign,2–3,HLTB main story (via Deku Deals),https://example.test/src,https://example.test/lookup,Priority lead,Curated niche lead,Not individually checked,,https://youtube.test/search,30\r\n"
	unknown := "\ufeffTitle,Year,Developer,Platforms,Stores,Genres,First-pass assessment,Why included,Source lines\r\n" +
		"Missing Game,2020,No Dev,W,steam,Indie,Candidate,Short campaign,40\r\n"

	result, err := ImportBasketScreening(store, map[string][]byte{
		"nisaba-pick-up-and-play.csv":              []byte(pickup),
		"nisaba-short-game-content-candidates.csv": []byte(content),
		"nisaba-under-10-hours.csv":                []byte(unknown),
	})
	if err != nil {
		t.Fatalf("import screening: %v", err)
	}
	if result.Files != 3 || result.Rows != 4 {
		t.Fatalf("files/rows = %d/%d, want 3/4", result.Files, result.Rows)
	}
	if result.Matched != 3 || result.Ambiguous != 0 || result.Unmatched != 1 {
		t.Fatalf("match counts = %+v", result)
	}
	if result.Candidates != 3 {
		t.Fatalf("candidates = %d, want 3", result.Candidates)
	}

	pool, err := store.ListBasketPool()
	if err != nil {
		t.Fatalf("list pool: %v", err)
	}
	if len(pool) != 3 {
		t.Fatalf("pool len = %d, want 3", len(pool))
	}
	var beta *db.BasketGameRow
	for i := range pool {
		if pool[i].ID == "beta" {
			beta = &pool[i]
		}
	}
	if beta == nil {
		t.Fatal("beta missing from pool")
	}
	if !beta.InShort || !beta.InYouTube || beta.InPickup {
		t.Fatalf("beta flags short=%v pickup=%v youtube=%v", beta.InShort, beta.InPickup, beta.InYouTube)
	}
	if beta.PublishedTimeText != "2–3" || beta.PublishedTimeHours != 3 {
		t.Fatalf("beta published time = %q / %v", beta.PublishedTimeText, beta.PublishedTimeHours)
	}
	if beta.SourcePriority != 1 {
		t.Fatalf("beta priority = %d", beta.SourcePriority)
	}
}

func TestImportHLTB(t *testing.T) {
	store := newBasketTestStore(t)

	raw := "\ufeff\"id\",\"name\",\"platform\",\"developer\",\"release_year\",\"main_story_polled\",\"main_story\",\"main_plus_sides_polled\",\"main_plus_sides\",\"completionist_polled\",\"completionist\",\"source_url\",\"crawled_at\"\r\n" +
		"\"1\",\"Alpha\",\"PC\",\"Dev One\",\"2020\",\"8\",\"4\",\"5\",\"6.5\",\"2\",\"9\",\"https://howlongtobeat.com/game/1\",\"2026-03-27T10:00:00Z\"\r\n" +
		"\"2\",\"Beta\",\"PC\",\"Dev Two\",\"2021\",\"10\",\"2.5\",\"\",\"\",\"\",\"\",\"https://howlongtobeat.com/game/2\",\"2026-03-27T10:00:00Z\"\r\n" +
		"\"3\",\"Unrelated\",\"PC\",\"Other\",\"1999\",\"4\",\"1\",\"\",\"\",\"\",\"\",\"https://howl.com/3\",\"2026-03-27T10:00:00Z\"\r\n"

	result, err := ImportHLTB(store, strings.NewReader(raw))
	if err != nil {
		t.Fatalf("import hltb: %v", err)
	}
	if result.Parsed != 3 || result.Matched != 2 || result.WithMainStory != 2 || result.Under5 != 2 || result.Under10 != 2 || result.Over10 != 0 {
		t.Fatalf("hltb result = %+v", result)
	}
	if result.Skipped != 1 || result.Ambiguous != 0 || result.Unmatched != 0 {
		t.Fatalf("hltb skip/amb/unm = %+v", result)
	}

	alpha, err := store.GetBasketGame("alpha")
	if err != nil {
		t.Fatalf("get alpha: %v", err)
	}
	if alpha == nil || !alpha.HasHLTB || alpha.MainStoryHours != 4 || alpha.MainStoryPolled != 8 || alpha.HLTBID != "1" {
		t.Fatalf("alpha hltb = %+v", alpha)
	}
	beta, err := store.GetBasketGame("beta")
	if err != nil {
		t.Fatalf("get beta: %v", err)
	}
	if beta == nil || beta.MainStoryHours != 2.5 || beta.MainPlusSidesHours != 0 || beta.CompletionistHours != 0 {
		t.Fatalf("beta hltb = %+v", beta)
	}
	summary, err := store.GetHLTBSummary()
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.MatchedGames != 2 || summary.WithMainStory != 2 || summary.Under5 != 2 || summary.SourceDate != "2026-03-27T10:00:00Z" {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestImportHLTBMergePreservesExisting(t *testing.T) {
	store := newBasketTestStore(t)

	first := "id,name,platform,developer,release_year,main_story_polled,main_story,source_url,crawled_at\n" +
		"1,Alpha,PC,Dev One,2020,8,4,https://howlongtobeat.com/game/1,2026-03-27T10:00:00Z\n" +
		"2,Beta,PC,Dev Two,2021,10,2.5,https://howlongtobeat.com/game/2,2026-03-27T10:00:00Z\n"
	if _, err := ImportHLTB(store, strings.NewReader(first)); err != nil {
		t.Fatalf("first import: %v", err)
	}

	delta := "id,name,platform,developer,release_year,main_story_polled,main_story,source_url,crawled_at\n" +
		"2,Beta,PC,Dev Two,2021,12,3.5,https://howlongtobeat.com/game/2,2026-12-19T10:00:00Z\n" +
		"9,Duplicate,PC,Same Dev,2020,5,7,https://howlongtobeat.com/game/9,2026-12-19T10:00:00Z\n"
	result, err := ImportHLTB(store, strings.NewReader(delta))
	if err != nil {
		t.Fatalf("delta import: %v", err)
	}
	if result.Matched != 2 {
		t.Fatalf("delta matched = %d, want 2", result.Matched)
	}

	alpha, err := store.GetBasketGame("alpha")
	if err != nil || alpha == nil || !alpha.HasHLTB || alpha.MainStoryHours != 4 || alpha.MainStoryPolled != 8 {
		t.Fatalf("alpha after delta = %+v, err=%v", alpha, err)
	}
	beta, err := store.GetBasketGame("beta")
	if err != nil || beta == nil || beta.MainStoryHours != 3.5 || beta.MainStoryPolled != 12 || beta.HLTBSourceDate != "2026-12-19T10:00:00Z" {
		t.Fatalf("beta after delta = %+v, err=%v", beta, err)
	}
	summary, err := store.GetHLTBSummary()
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.TotalRows != 3 || summary.MatchedGames != 3 {
		t.Fatalf("summary after delta = %+v, want 3 rows/games", summary)
	}
	exported, err := store.ListMatchedHLTBForExport()
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(exported) != 3 {
		t.Fatalf("export rows = %d, want 3", len(exported))
	}
}
