package db

import "regexp"

// dlcTitlePattern matches titles that clearly identify DLC or bonus content,
// regardless of which store or import path supplied the game.
var dlcTitlePattern = regexp.MustCompile(`(?i)(\bdlc\b|\bseason pass\b|\bexpansions?\b|\bsoundtracks?\b|\bart ?book\b|\badd-?ons?\b|\bupgrades?\b|\bgoodies\b|\bcontent packs?\b|\bcosmetic packs?\b|\bskin packs?\b|\bredistributable\b|\bbonus content\b)`)

// IsDLCTitle reports whether a game title names DLC or bonus content.
func IsDLCTitle(title string) bool {
	return dlcTitlePattern.MatchString(title)
}

// BackfillDLCFlags marks existing top-level library rows whose titles match
// the DLC detector. Explicit flags (for example Heroic's is_dlc) are kept.
func (s *Store) BackfillDLCFlags() (int, error) {
	rows, err := s.db.Query(`SELECT id, title FROM games WHERE is_dlc = 0`)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id, title string
		if err := rows.Scan(&id, &title); err != nil {
			rows.Close()
			return 0, err
		}
		if IsDLCTitle(title) {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	for _, id := range ids {
		if _, err := s.db.Exec(`UPDATE games SET is_dlc = 1 WHERE id = ?`, id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
