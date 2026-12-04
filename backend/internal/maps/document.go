package maps

import (
	"encoding/json"
	"fmt"
	"sort"
)

// summary pulls the list title and city out of a draft without requiring it to be
// valid. The title is the default-locale text, else any locale, else the map id.
func summary(draft []byte, id string) (string, *string) {
	var d struct {
		Map struct {
			Title         map[string]string `json:"title"`
			City          string            `json:"city"`
			DefaultLocale string            `json:"default_locale"`
		} `json:"map"`
	}
	if json.Unmarshal(draft, &d) != nil {
		return id, nil
	}
	title := d.Map.Title[d.Map.DefaultLocale]
	if title == "" {
		locales := make([]string, 0, len(d.Map.Title))
		for l := range d.Map.Title {
			locales = append(locales, l)
		}
		sort.Strings(locales)
		for _, l := range locales {
			if title = d.Map.Title[l]; title != "" {
				break
			}
		}
	}
	if title == "" {
		title = id
	}
	var city *string
	if d.Map.City != "" {
		city = &d.Map.City
	}
	return title, city
}

// rewriteMeta sets map.id and map.version (0 for drafts, N on publish). The
// output is canonical JSON (sorted keys), so document_sha256 is reproducible.
func rewriteMeta(doc []byte, id string, version int) ([]byte, error) {
	var d map[string]any
	if err := json.Unmarshal(doc, &d); err != nil {
		return nil, fmt.Errorf("decode document: %w", err)
	}
	meta, ok := d["map"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("document has no map object")
	}
	meta["id"], meta["version"] = id, version
	return json.Marshal(d)
}

// skeleton is the starting draft for a new map: enough to open in the editor,
// not yet publishable (it has no stops).
func skeleton(id string) []byte {
	b, _ := json.Marshal(map[string]any{
		"schema_version": "1.0.0",
		"map": map[string]any{
			"id": id, "version": 0, "kind": "race", "title": map[string]string{"en-US": id},
			"city": "New York City", "default_locale": "en-US", "timezone": "America/New_York",
		},
		"route": map[string]any{"mode": "linear"},
		"rules": map[string]any{},
		"stops": []any{},
	})
	return b
}
