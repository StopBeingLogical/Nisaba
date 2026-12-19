package handlers

import (
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"nisaba/db"
	storesync "nisaba/sync"
)

type basketFilters struct {
	View            string
	Mode            string
	Minutes         int
	Energy          string
	Device          string
	RecordingIntent string
	Status          string
	ShowAll         bool
}

type basketCounts struct {
	Options int
	Short   int
	Pickup  int
	YouTube int
	Content int
	Basket  int
}

type basketViewTab struct {
	View   string
	Label  string
	Count  int
	URL    string
	Active bool
}

type basketCardView struct {
	ID                string
	Title             string
	Developer         string
	ReleaseYear       string
	Description       string
	ShortDescription  string
	Artwork           db.Artwork
	Genres            []string
	Stores            []string
	Windows           bool
	Mac               bool
	Linux             bool
	Installed         bool
	SteamDeckVerified string
	PlayStatus        string

	HasCandidate     bool
	InShort          bool
	InPickup         bool
	InYouTube        bool
	ShortRationale   string
	PickupRationale  string
	YouTubeRationale string
	SessionType      string
	SourcePriority   int
	WhySuggested     string
	SourceFile       string
	SourceLines      string

	HasHLTB             bool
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

	PublishedTimeHours float64
	PublishedTimeText  string
	TimeSourceType     string
	TimeSourceURL      string
	TimeHours          float64
	TimeDisplay        string
	TimeIsProvisional  bool
	TimeSourceLabel    string
	HasTime            bool

	SessionMinutesMin int
	SessionMinutesMax int
	SessionDisplay    string
	MentalDemand      string
	ContentPotential  string

	InBasket             bool
	Priority             int
	PriorityLabel        string
	Status               string
	StatusLabel          string
	RecordingIntent      string
	RecordingIntentLabel string
	RecordingStatus      string
	RecordingStatusLabel string
	ContentAngle         string
	Why                  string
	Notes                string
	PlayStructure        string
	MechanicalDemand     string
	NarrativeInvestment  string
	LearningCurve        string
	ResumeFriction       string
	Mood                 string
	InputPreference      string
}

func titleCaseLabel(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "_", " "))
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func formatHoursLabel(v float64) string {
	if v <= 0 {
		return ""
	}
	if v == float64(int64(v)) {
		return fmt.Sprintf("%dh", int64(v))
	}
	return fmt.Sprintf("%.1fh", v)
}

func (v basketCardView) MainStoryLabel() string     { return formatHoursLabel(v.MainStoryHours) }
func (v basketCardView) MainPlusLabel() string      { return formatHoursLabel(v.MainPlusSidesHours) }
func (v basketCardView) CompletionistLabel() string { return formatHoursLabel(v.CompletionistHours) }
func (v basketCardView) PublishedTimeLabel() string {
	if v.PublishedTimeText != "" {
		return v.PublishedTimeText
	}
	return formatHoursLabel(v.PublishedTimeHours)
}
func (v basketCardView) IsShortByTime() bool {
	return v.HasHLTB && v.MainStoryHours > 0 && v.MainStoryHours <= 10
}

func basketDisplayTime(r db.BasketGameRow) (hours float64, display, source string, provisional, ok bool) {
	if r.HasHLTB && r.MainStoryHours > 0 {
		return r.MainStoryHours, formatHoursLabel(r.MainStoryHours) + " main story", "HLTB main story", false, true
	}
	if r.PublishedTimeHours > 0 {
		text := r.PublishedTimeText
		if text == "" {
			text = formatHoursLabel(r.PublishedTimeHours)
		}
		src := firstNonEmpty(r.TimeSourceType, "Provisional screening estimate")
		return r.PublishedTimeHours, text + " (provisional)", src, true, true
	}
	return 0, "", "", false, false
}

func (h *Handler) basketCard(r db.BasketGameRow) basketCardView {
	v := basketCardView{
		ID:                  r.ID,
		Title:               r.Title,
		Developer:           r.Developer,
		ReleaseYear:         r.ReleaseYear,
		Description:         r.Description,
		ShortDescription:    r.ShortDescription,
		Artwork:             r.Artwork(),
		Genres:              r.Genres(),
		Stores:              r.Stores(),
		Windows:             r.Windows,
		Mac:                 r.Mac,
		Linux:               r.Linux,
		Installed:           r.Installed,
		SteamDeckVerified:   r.SteamDeckVerified,
		PlayStatus:          r.PlayStatus,
		HasCandidate:        r.HasCandidate,
		InShort:             r.InShort,
		InPickup:            r.InPickup,
		InYouTube:           r.InYouTube,
		ShortRationale:      r.ShortRationale,
		PickupRationale:     r.PickupRationale,
		YouTubeRationale:    r.YouTubeRationale,
		SessionType:         r.SessionType,
		SourcePriority:      r.SourcePriority,
		SourceFile:          r.SourceFile,
		SourceLines:         r.SourceLines,
		HasHLTB:             r.HasHLTB,
		HLTBName:            r.HLTBName,
		HLTBPlatform:        r.HLTBPlatform,
		HLTBSourceURL:       r.HLTBSourceURL,
		HLTBSourceDate:      r.HLTBSourceDate,
		HLTBMatchMethod:     r.HLTBMatchMethod,
		HLTBMatchConfidence: r.HLTBMatchConfidence,
		MainStoryHours:      r.MainStoryHours,
		MainPlusSidesHours:  r.MainPlusSidesHours,
		CompletionistHours:  r.CompletionistHours,
		MainStoryPolled:     r.MainStoryPolled,
		MainPlusSidesPolled: r.MainPlusSidesPolled,
		CompletionistPolled: r.CompletionistPolled,
		PublishedTimeHours:  r.PublishedTimeHours,
		PublishedTimeText:   r.PublishedTimeText,
		TimeSourceType:      r.TimeSourceType,
		TimeSourceURL:       r.TimeSourceURL,
		SessionMinutesMin:   r.SessionMinutesMin,
		SessionMinutesMax:   r.SessionMinutesMax,
		MentalDemand:        r.MentalDemand,
		ContentPotential:    r.ContentPotential,
		InBasket:            r.InBasket,
		Priority:            r.Priority,
		Status:              r.Status,
		RecordingIntent:     r.RecordingIntent,
		RecordingStatus:     r.RecordingStatus,
		ContentAngle:        r.ContentAngle,
		Why:                 r.Why,
		Notes:               r.Notes,
		PlayStructure:       r.PlayStructure,
		MechanicalDemand:    r.MechanicalDemand,
		NarrativeInvestment: r.NarrativeInvestment,
		LearningCurve:       r.LearningCurve,
		ResumeFriction:      r.ResumeFriction,
		Mood:                r.Mood,
		InputPreference:     r.InputPreference,
	}
	v.TimeHours, v.TimeDisplay, v.TimeSourceLabel, v.TimeIsProvisional, v.HasTime = basketDisplayTime(r)
	switch {
	case r.SessionMinutesMin > 0 && r.SessionMinutesMax > 0 && r.SessionMinutesMin != r.SessionMinutesMax:
		v.SessionDisplay = fmt.Sprintf("%d–%d min", r.SessionMinutesMin, r.SessionMinutesMax)
	case r.SessionMinutesMax > 0:
		v.SessionDisplay = fmt.Sprintf("%d min", r.SessionMinutesMax)
	case r.SessionMinutesMin > 0:
		v.SessionDisplay = fmt.Sprintf("%d+ min", r.SessionMinutesMin)
	default:
		v.SessionDisplay = "unknown"
	}
	switch r.Priority {
	case 1:
		v.PriorityLabel = "Low"
	case 2:
		v.PriorityLabel = "Medium"
	case 3:
		v.PriorityLabel = "High"
	default:
		v.PriorityLabel = "Unranked"
	}
	if r.InBasket {
		v.StatusLabel = titleCaseLabel(r.Status)
	} else {
		v.StatusLabel = "Not in basket"
	}
	v.RecordingIntentLabel = titleCaseLabel(r.RecordingIntent)
	v.RecordingStatusLabel = titleCaseLabel(r.RecordingStatus)
	var reasons []string
	for _, s := range []string{r.Why, r.ShortRationale, r.PickupRationale, r.YouTubeRationale} {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		dup := false
		for _, existing := range reasons {
			if existing == s {
				dup = true
				break
			}
		}
		if !dup {
			reasons = append(reasons, s)
		}
	}
	v.WhySuggested = strings.Join(reasons, " · ")
	return v
}

func cardIsShort(v basketCardView) bool {
	return v.InShort || (v.IsShortByTime() && !strings.Contains(strings.ToLower(v.SessionType), "run"))
}

func cardFitsMinutes(v basketCardView, minutes int, mode string) bool {
	if minutes <= 0 {
		return true
	}
	if mode == "content" {
		if !v.HasTime {
			return false
		}
		if strings.Contains(strings.ToLower(v.SessionType), "run") {
			return false
		}
		return v.TimeHours*60 <= float64(minutes)
	}
	if v.SessionMinutesMax > 0 {
		return v.SessionMinutesMax <= minutes
	}
	if v.SessionMinutesMin > 0 {
		return v.SessionMinutesMin <= minutes
	}
	if v.HasTime {
		return v.TimeHours*60 <= float64(minutes)
	}
	return false
}

func cardMatchesBase(v basketCardView, f basketFilters) bool {
	if f.Mode == "content" && !v.InYouTube {
		return false
	}
	if !cardFitsMinutes(v, f.Minutes, f.Mode) {
		return false
	}
	if f.Energy != "" && v.MentalDemand != f.Energy {
		return false
	}
	switch f.Device {
	case "pc":
		if !v.Windows {
			return false
		}
	case "mac":
		if !v.Mac {
			return false
		}
	case "linux":
		if !v.Linux {
			return false
		}
	case "deck":
		if v.SteamDeckVerified != "verified" && v.SteamDeckVerified != "playable" {
			return false
		}
	}
	if f.RecordingIntent != "" && v.RecordingIntent != f.RecordingIntent {
		return false
	}
	if f.Status != "" && (!v.InBasket || v.Status != f.Status) {
		return false
	}
	return true
}

func cardMatchesView(v basketCardView, view string) bool {
	switch view {
	case "basket":
		return v.InBasket
	case "short":
		return cardIsShort(v)
	case "pickup":
		return v.InPickup
	case "youtube":
		return v.InYouTube
	case "content":
		return cardIsShort(v) && v.InYouTube
	default:
		return true
	}
}

func priorityRank(s string) int {
	switch s {
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func basketLess(a, b basketCardView, mode string) bool {
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	if a.InBasket != b.InBasket {
		return a.InBasket
	}
	if mode == "content" {
		pa, pb := a.SourcePriority, b.SourcePriority
		if pa == 0 {
			pa = 999
		}
		if pb == 0 {
			pb = 999
		}
		if pa != pb {
			return pa < pb
		}
		if ra, rb := priorityRank(a.ContentPotential), priorityRank(b.ContentPotential); ra != rb {
			return ra > rb
		}
		if a.HasTime != b.HasTime {
			return a.HasTime
		}
		if a.TimeHours > 0 && b.TimeHours > 0 && a.TimeHours != b.TimeHours {
			return a.TimeHours < b.TimeHours
		}
	}
	if a.HasTime != b.HasTime {
		return a.HasTime
	}
	ra, rb := priorityRank(a.MentalDemand), priorityRank(b.MentalDemand)
	if a.MentalDemand == "low" && b.MentalDemand != "low" {
		return true
	}
	if b.MentalDemand == "low" && a.MentalDemand != "low" {
		return false
	}
	if ra != rb {
		return ra < rb
	}
	if a.TimeHours > 0 && b.TimeHours > 0 && a.TimeHours != b.TimeHours {
		return a.TimeHours < b.TimeHours
	}
	return strings.ToLower(a.Title) < strings.ToLower(b.Title)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Basket renders the game selection decision page.
func (h *Handler) Basket(w http.ResponseWriter, r *http.Request) {
	const limitDefault = 5
	q := r.URL.Query()
	view := q.Get("view")
	switch view {
	case "options", "basket", "short", "pickup", "youtube", "content":
	default:
		view = "content"
	}
	mode := q.Get("mode")
	if mode != "content" {
		mode = "personal"
	}
	filters := basketFilters{
		View:            view,
		Mode:            mode,
		Energy:          q.Get("energy"),
		Device:          q.Get("device"),
		RecordingIntent: q.Get("recording_intent"),
		Status:          q.Get("status"),
		ShowAll:         q.Get("all") == "1",
	}
	if filters.Energy != "low" && filters.Energy != "moderate" && filters.Energy != "high" {
		filters.Energy = ""
	}
	switch filters.Device {
	case "pc", "mac", "linux", "deck":
	default:
		filters.Device = ""
	}
	switch filters.RecordingIntent {
	case "none", "first_impressions", "full_playthrough", "retrospective":
	default:
		filters.RecordingIntent = ""
	}
	switch filters.Status {
	case "queued", "playing", "finished", "dropped", "deferred":
	default:
		filters.Status = ""
	}
	if n, err := strconv.Atoi(q.Get("minutes")); err == nil && n > 0 {
		filters.Minutes = n
	}

	pool, err := h.store.ListBasketPool()
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	baseCards := make([]basketCardView, 0, len(pool))
	for _, row := range pool {
		baseCards = append(baseCards, h.basketCard(row))
	}

	counts := basketCounts{Options: len(baseCards)}
	baseFiltered := make([]basketCardView, 0, len(baseCards))
	for _, c := range baseCards {
		if c.InBasket {
			counts.Basket++
		}
		if cardIsShort(c) {
			counts.Short++
		}
		if c.InPickup {
			counts.Pickup++
		}
		if c.InYouTube {
			counts.YouTube++
		}
		if cardIsShort(c) && c.InYouTube {
			counts.Content++
		}
		if cardMatchesBase(c, filters) {
			baseFiltered = append(baseFiltered, c)
		}
	}
	filtered := make([]basketCardView, 0, len(baseFiltered))
	for _, c := range baseFiltered {
		if cardMatchesView(c, view) {
			filtered = append(filtered, c)
		}
	}
	sortMode := mode
	if view == "content" {
		sortMode = "content"
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return basketLess(filtered[i], filtered[j], sortMode)
	})
	totalMatching := len(filtered)
	shown := filtered
	if !filters.ShowAll && len(shown) > limitDefault {
		shown = shown[:limitDefault]
	}

	base, err := h.baseData("basket")
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}

	viewDefs := []struct {
		Key   string
		Label string
		Count int
	}{
		{"content", "Short × video", counts.Content},
		{"short", "Under 10 hours", counts.Short},
		{"pickup", "Pick-up & play", counts.Pickup},
		{"youtube", "Video opportunities", counts.YouTube},
		{"options", "All candidates", counts.Options},
		{"basket", "My basket", counts.Basket},
	}
	var tabs []basketViewTab
	for _, d := range viewDefs {
		v := buildBasketURL(filters, d.Key, false)
		tabs = append(tabs, basketViewTab{
			View:   d.Key,
			Label:  d.Label,
			Count:  d.Count,
			URL:    v,
			Active: d.Key == view,
		})
	}
	showAllURL := buildBasketURL(filters, view, true)
	resetURL := "/basket?view=" + url.QueryEscape(view)

	screeningSummary, _ := h.store.GetScreeningSummary()
	hltbSummary, _ := h.store.GetHLTBSummary()
	catalogCount, _ := h.store.CountGames()

	base["BasketCards"] = shown
	base["BasketFilters"] = filters
	base["BasketCounts"] = counts
	base["BasketViewTabs"] = tabs
	base["BasketTotalMatching"] = totalMatching
	base["BasketShown"] = len(shown)
	base["BasketShowAllURL"] = showAllURL
	base["BasketResetURL"] = resetURL
	base["BasketNext"] = r.URL.RequestURI()
	base["ScreeningSummary"] = screeningSummary
	base["HLTBSummary"] = hltbSummary
	base["CatalogGames"] = catalogCount
	base["Notice"] = q.Get("notice")
	base["Error"] = q.Get("error")
	h.render(w, "basket.html", base)
}

func buildBasketURL(f basketFilters, view string, showAll bool) string {
	q := url.Values{}
	q.Set("view", view)
	if f.Mode != "" && f.Mode != "personal" {
		q.Set("mode", f.Mode)
	}
	if f.Minutes > 0 {
		q.Set("minutes", strconv.Itoa(f.Minutes))
	}
	if f.Energy != "" {
		q.Set("energy", f.Energy)
	}
	if f.Device != "" {
		q.Set("device", f.Device)
	}
	if f.RecordingIntent != "" {
		q.Set("recording_intent", f.RecordingIntent)
	}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	if showAll {
		q.Set("all", "1")
	}
	return "/basket?" + q.Encode()
}

func safeBasketNext(next string) string {
	next = strings.TrimSpace(next)
	if strings.HasPrefix(next, "/basket") || strings.HasPrefix(next, "/library/") {
		return next
	}
	return "/basket"
}

// QuickAddBasketItem adds a game to the basket with sensible defaults.
func (h *Handler) QuickAddBasketItem(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "id")
	_ = r.ParseForm()
	next := safeBasketNext(r.FormValue("next"))
	existing, err := h.store.GetBasketItem(gameID)
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	if existing == nil {
		item := db.BasketItem{
			GameID:           gameID,
			Priority:         1,
			Status:           "queued",
			MentalDemand:     "unknown",
			ContentPotential: "unknown",
			RecordingIntent:  "none",
			RecordingStatus:  "unrecorded",
		}
		if err := h.store.UpsertBasketItem(item); err != nil {
			http.Error(w, "db error", http.StatusInternalServerError)
			return
		}
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func allowedBasketValue(v, def string, allowed ...string) string {
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return def
}

func parseOptionalPositiveInt(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// SaveBasketItem saves the user's basket fields for one game.
func (h *Handler) SaveBasketItem(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	next := safeBasketNext(r.FormValue("next"))
	priority, _ := strconv.Atoi(r.FormValue("priority"))
	if priority < 0 || priority > 3 {
		priority = 0
	}
	minMins := parseOptionalPositiveInt(r.FormValue("session_minutes_min"))
	maxMins := parseOptionalPositiveInt(r.FormValue("session_minutes_max"))
	if minMins > 0 && maxMins > 0 && maxMins < minMins {
		minMins, maxMins = maxMins, minMins
	}
	item := db.BasketItem{
		GameID:              gameID,
		Priority:            priority,
		Status:              allowedBasketValue(r.FormValue("status"), "queued", "queued", "playing", "finished", "dropped", "deferred"),
		MentalDemand:        allowedBasketValue(r.FormValue("mental_demand"), "unknown", "low", "moderate", "high", "unknown"),
		ContentPotential:    allowedBasketValue(r.FormValue("content_potential"), "unknown", "low", "medium", "high", "unknown"),
		SessionMinutesMin:   minMins,
		SessionMinutesMax:   maxMins,
		PlayStructure:       strings.TrimSpace(r.FormValue("play_structure")),
		MechanicalDemand:    strings.TrimSpace(r.FormValue("mechanical_demand")),
		NarrativeInvestment: strings.TrimSpace(r.FormValue("narrative_investment")),
		LearningCurve:       strings.TrimSpace(r.FormValue("learning_curve")),
		ResumeFriction:      strings.TrimSpace(r.FormValue("resume_friction")),
		Mood:                strings.TrimSpace(r.FormValue("mood")),
		InputPreference:     strings.TrimSpace(r.FormValue("input_preference")),
		RecordingIntent:     allowedBasketValue(r.FormValue("recording_intent"), "none", "none", "first_impressions", "full_playthrough", "retrospective"),
		RecordingStatus:     allowedBasketValue(r.FormValue("recording_status"), "unrecorded", "unrecorded", "recorded", "editing", "published"),
		ContentAngle:        strings.TrimSpace(r.FormValue("content_angle")),
		Why:                 strings.TrimSpace(r.FormValue("why")),
		Notes:               strings.TrimSpace(r.FormValue("notes")),
	}
	if err := h.store.UpsertBasketItem(item); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// RemoveBasketItem removes a game from the basket (candidate data is kept).
func (h *Handler) RemoveBasketItem(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "id")
	_ = r.ParseForm()
	next := safeBasketNext(r.FormValue("next"))
	if err := h.store.RemoveBasketItem(gameID); err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func basketNoticeRedirect(w http.ResponseWriter, r *http.Request, key, msg string) {
	q := url.Values{}
	q.Set(key, msg)
	http.Redirect(w, r, "/basket?"+q.Encode(), http.StatusSeeOther)
}

// ImportBasketScreening accepts one or more screening CSV uploads.
func (h *Handler) ImportBasketScreening(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		basketNoticeRedirect(w, r, "error", "Could not read upload: "+err.Error())
		return
	}
	files := map[string][]byte{}
	for _, field := range []string{"files", "file"} {
		for _, fh := range r.MultipartForm.File[field] {
			f, err := fh.Open()
			if err != nil {
				basketNoticeRedirect(w, r, "error", "Could not open "+fh.Filename+": "+err.Error())
				return
			}
			data, err := io.ReadAll(f)
			_ = f.Close()
			if err != nil {
				basketNoticeRedirect(w, r, "error", "Could not read "+fh.Filename+": "+err.Error())
				return
			}
			name := filepath.Base(fh.Filename)
			files[name] = data
		}
	}
	if len(files) == 0 {
		basketNoticeRedirect(w, r, "error", "Choose one or more screening CSV files to upload.")
		return
	}
	result, err := storesync.ImportBasketScreening(h.store, files)
	if err != nil {
		basketNoticeRedirect(w, r, "error", "Screening import failed: "+err.Error())
		return
	}
	msg := fmt.Sprintf("Screening import: %d file(s), %d rows reconciled (%d matched, %d ambiguous, %d unmatched); %d catalog candidates linked.",
		result.Files, result.Rows, result.Matched, result.Ambiguous, result.Unmatched, result.Candidates)
	if len(result.Errors) > 0 {
		msg += " Issues: " + strings.Join(result.Errors, "; ")
	}
	log.Printf("basket screening import: %s", msg)
	basketNoticeRedirect(w, r, "notice", msg)
}

// ExportHLTB serves the currently matched HLTB rows as a CSV in the import format.
func (h *Handler) ExportHLTB(w http.ResponseWriter, r *http.Request) {
	rows, err := h.store.ListMatchedHLTBForExport()
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="nisaba-hltb.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"id", "name", "platform", "developer", "release_year",
		"main_story_polled", "main_story", "main_plus_sides_polled", "main_plus_sides",
		"completionist_polled", "completionist", "source_url", "crawled_at"})
	floatCell := func(p *float64) string {
		if p == nil {
			return ""
		}
		return strconv.FormatFloat(*p, 'f', -1, 64)
	}
	intCell := func(p *int) string {
		if p == nil {
			return ""
		}
		return strconv.Itoa(*p)
	}
	for _, row := range rows {
		_ = cw.Write([]string{row.HLTBID, row.Name, row.Platform, row.Developer, row.ReleaseYear,
			intCell(row.MainStoryPolled), floatCell(row.MainStoryHours),
			intCell(row.MainPlusSidesPolled), floatCell(row.MainPlusSidesHours),
			intCell(row.CompletionistPolled), floatCell(row.CompletionistHours),
			row.SourceURL, row.SourceDate})
	}
	cw.Flush()
}

// ImportHLTB accepts an HLTB-format CSV upload.
func (h *Handler) ImportHLTB(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		basketNoticeRedirect(w, r, "error", "Could not read upload: "+err.Error())
		return
	}
	fh, _, err := r.FormFile("file")
	if err != nil {
		basketNoticeRedirect(w, r, "error", "Choose an HLTB CSV file to upload.")
		return
	}
	defer fh.Close()
	result, err := storesync.ImportHLTB(h.store, fh)
	if err != nil {
		basketNoticeRedirect(w, r, "error", "HLTB import failed: "+err.Error())
		return
	}
	msg := fmt.Sprintf("HLTB import: %d rows parsed; %d catalog games matched (%d with main story: %d ≤5h, %d ≤10h, %d >10h; median %.1fh). %d ambiguous, %d unmatched, %d skipped; %d malformed.",
		result.Parsed, result.Matched, result.WithMainStory, result.Under5, result.Under10, result.Over10,
		result.MedianMainStory, result.Ambiguous, result.Unmatched, result.Skipped, result.Malformed)
	log.Printf("basket HLTB import: %s", msg)
	basketNoticeRedirect(w, r, "notice", msg)
}
