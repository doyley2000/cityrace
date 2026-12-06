package maps

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/doyley2000/cityrace/backend/internal/mapdef"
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

// RuleAssetNotUploaded flags an asset with no verified upload at its storage_key.
const RuleAssetNotUploaded = "asset_not_uploaded"

// freeze sets every asset's bytes and sha256 from its verified upload. Assets
// without one make it fail with an InvalidError naming them.
func (s *Service) freeze(ctx context.Context, doc []byte) ([]byte, error) {
	var d map[string]any
	if err := json.Unmarshal(doc, &d); err != nil {
		return nil, fmt.Errorf("decode document: %w", err)
	}
	list, _ := d["assets"].([]any)
	keys := make([]string, 0, len(list))
	for _, a := range list {
		if k, ok := a.(map[string]any)["storage_key"].(string); ok {
			keys = append(keys, k)
		}
	}
	verified, err := s.assets.Verified(ctx, keys)
	if err != nil {
		return nil, err
	}
	var missing []mapdef.Issue
	for i, a := range list {
		asset := a.(map[string]any)
		k, _ := asset["storage_key"].(string)
		v, ok := verified[k]
		if !ok {
			missing = append(missing, mapdef.Issue{
				Path: fmt.Sprintf("/assets/%d/storage_key", i), Rule: RuleAssetNotUploaded, Severity: mapdef.SeverityError,
				Message: fmt.Sprintf("asset %v has no completed upload at storage_key %q", asset["id"], k),
			})
			continue
		}
		asset["bytes"], asset["sha256"] = v.Bytes, v.SHA256
	}
	if missing != nil {
		return nil, &InvalidError{Report: mapdef.Report{Valid: false, Issues: missing}}
	}
	return json.Marshal(d)
}

type latLng struct{ Lat, Lng float64 }

// startPoint is where the catalogue measures distance from: the staging point
// if there is one, else route.first_stop_id, else the first stop.
func startPoint(doc []byte) latLng {
	var d struct {
		Start *struct {
			Location latLng `json:"location"`
		} `json:"start"`
		Route struct {
			FirstStopID string `json:"first_stop_id"`
		} `json:"route"`
		Stops []struct {
			ID       string `json:"id"`
			Location latLng `json:"location"`
		} `json:"stops"`
	}
	_ = json.Unmarshal(doc, &d)
	if d.Start != nil {
		return d.Start.Location
	}
	for _, st := range d.Stops {
		if st.ID == d.Route.FirstStopID {
			return st.Location
		}
	}
	if len(d.Stops) > 0 {
		return d.Stops[0].Location
	}
	return latLng{}
}
