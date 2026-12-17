package handlers

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"nisaba/db"
)

type gameCollectionsData struct {
	GameID      string
	Collections []db.CollectionRow
	Available   []db.CollectionRow
	Message     string
}

// Collections renders the collections management page.
func (h *Handler) Collections(w http.ResponseWriter, r *http.Request) {
	base, err := h.baseData("collections")
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	all, err := h.store.ListCollections()
	if err != nil {
		http.Error(w, "db error", http.StatusInternalServerError)
		return
	}
	var steam, local []db.CollectionRow
	for _, c := range all {
		if c.Source == "steam" {
			steam = append(steam, c)
		} else {
			local = append(local, c)
		}
	}
	base["SteamCollections"] = steam
	base["LocalCollections"] = local
	h.render(w, "collections.html", base)
}

// CreateCollection creates a local collection.
func (h *Handler) CreateCollection(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name != "" {
		existing, err := h.store.FindLocalCollectionByName(name)
		if err == nil && existing == "" {
			_ = h.store.InsertLocalCollection(uuid.New().String(), name)
		}
	}
	http.Redirect(w, r, "/collections", http.StatusSeeOther)
}

// RenameCollection renames a local collection.
func (h *Handler) RenameCollection(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id := chi.URLParam(r, "id")
	if name := strings.TrimSpace(r.FormValue("name")); name != "" {
		_, _ = h.store.RenameLocalCollection(id, name)
	}
	http.Redirect(w, r, "/collections", http.StatusSeeOther)
}

// DeleteCollection removes a local collection.
func (h *Handler) DeleteCollection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_, _ = h.store.DeleteLocalCollection(id)
	http.Redirect(w, r, "/collections", http.StatusSeeOther)
}

func (h *Handler) gameCollectionsData(gameID string) gameCollectionsData {
	assigned, _ := h.store.GameCollections(gameID)
	all, _ := h.store.ListCollections()
	seen := make(map[string]bool, len(assigned))
	for _, c := range assigned {
		seen[c.ID] = true
	}
	var available []db.CollectionRow
	for _, c := range all {
		if c.Source == "local" && !seen[c.ID] {
			available = append(available, c)
		}
	}
	return gameCollectionsData{
		GameID:      gameID,
		Collections: assigned,
		Available:   available,
	}
}

// AddGameCollection adds a game to a local collection, creating it when a new
// name is entered. Steam collections are read-only and cannot be edited here.
func (h *Handler) AddGameCollection(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	newName := strings.TrimSpace(r.FormValue("new_name"))
	collectionID := strings.TrimSpace(r.FormValue("collection_id"))
	var msg string

	if newName != "" {
		existing, err := h.store.FindLocalCollectionByName(newName)
		if err != nil {
			msg = "Could not add to collection."
		} else if existing != "" {
			collectionID = existing
		} else {
			id := uuid.New().String()
			if err := h.store.InsertLocalCollection(id, newName); err != nil {
				msg = "Could not create collection."
			} else {
				collectionID = id
			}
		}
	}

	if msg == "" && collectionID != "" {
		c, err := h.store.GetCollection(collectionID)
		if err != nil || c == nil || c.Source != "local" {
			msg = "Only local collections can be edited here."
		} else if err := h.store.AddGameToCollection(gameID, collectionID); err != nil {
			msg = "Could not add to collection."
		}
	} else if msg == "" {
		msg = "Choose a collection or enter a new name."
	}

	data := h.gameCollectionsData(gameID)
	data.Message = msg
	h.renderPartial(w, "game_collections_partial.html", data)
}

// RemoveGameCollection removes a game from a local collection.
func (h *Handler) RemoveGameCollection(w http.ResponseWriter, r *http.Request) {
	gameID := chi.URLParam(r, "id")
	collectionID := chi.URLParam(r, "cid")
	_ = h.store.RemoveGameFromCollection(gameID, collectionID)
	h.renderPartial(w, "game_collections_partial.html", h.gameCollectionsData(gameID))
}
