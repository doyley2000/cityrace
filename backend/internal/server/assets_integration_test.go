package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"testing"

	"github.com/doyley2000/cityrace/backend/internal/platform/s3/s3test"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// uploadSlot asks for a slot and returns the decoded UploadSlot.
func (a *authHarness) uploadSlot(token, assetID, kind, mime string, body []byte, withSHA bool) (int, map[string]any) {
	a.t.Helper()
	req := map[string]any{"map_id": seedMapID, "asset_id": assetID, "kind": kind, "mime_type": mime, "bytes": len(body)}
	if withSHA {
		req["sha256"] = sha(body)
	}
	b, _ := json.Marshal(req)
	return a.do("POST", "/v1/admin/assets/uploads", token, string(b))
}

// put sends body to a presigned slot with the headers it asks for.
func put(t *testing.T, slot map[string]any, body []byte) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "PUT", str(slot, "url"), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range slot["headers"].(map[string]any) {
		req.Header.Set(k, v.(string))
	}
	req.ContentLength = int64(len(body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestAdminAssetUploads(t *testing.T) {
	s3test.Require(t)
	a := newAuthHarness(t, true)
	ed := a.signIn("editor@example.com", "editor")
	player := a.signIn("player@example.com")
	img := pngBytes(t)

	if code, p := a.uploadSlot(player, "cover", "image", "image/png", img, false); code != 403 {
		t.Errorf("player upload: %d %v", code, p)
	}
	if code, p := a.uploadSlot(ed, "cover", "image", "image/gif", img, false); code != 415 || p["code"] != "unsupported_media_type" {
		t.Errorf("gif: %d %v", code, p)
	}
	if code, p := a.uploadSlot(ed, "cover", "audio", "image/png", img, false); code != 415 {
		t.Errorf("kind/mime mismatch: %d %v", code, p)
	}
	if code, p := a.do("POST", "/v1/admin/assets/uploads", ed,
		fmt.Sprintf(`{"map_id":%q,"asset_id":"cover","kind":"image","mime_type":"image/png","bytes":%d}`, seedMapID, 11<<20)); code != 413 {
		t.Errorf("11 MB image: %d %v", code, p)
	}

	// Happy path with a declared checksum: PUT, complete, complete again.
	code, slot := a.uploadSlot(ed, "cover", "image", "image/png", img, true)
	if code != 201 || slot["method"] != "PUT" {
		t.Fatalf("slot: %d %v", code, slot)
	}
	done := "/v1/admin/assets/uploads/" + str(slot, "upload_id") + "/complete"
	if code, p := a.do("POST", done, ed, ""); code != 409 || p["code"] != "upload_missing" {
		t.Errorf("complete before PUT: %d %v", code, p)
	}
	tampered := append(bytes.Clone(img[:len(img)-1]), img[len(img)-1]^0xFF)
	if code := put(t, slot, tampered); code < 400 {
		t.Errorf("PUT with bytes that do not match the signed checksum: %d", code)
	}
	if code := put(t, slot, img); code != 200 {
		t.Fatalf("PUT: %d", code)
	}
	code, asset := a.do("POST", done, ed, "")
	if code != 200 || asset["id"] != "cover" || asset["sha256"] != sha(img) || asset["storage_key"] != slot["storage_key"] ||
		int(asset["bytes"].(float64)) != len(img) {
		t.Fatalf("complete: %d %v", code, asset)
	}
	if code, again := a.do("POST", done, ed, ""); code != 200 || again["sha256"] != asset["sha256"] {
		t.Errorf("complete twice: %d %v", code, again)
	}

	// Bytes that are not what the slot says: stays pending, 409.
	notPNG := bytes.Repeat([]byte("x"), 64)
	_, slot = a.uploadSlot(ed, "cover", "image", "image/png", notPNG, false)
	if code := put(t, slot, notPNG); code != 200 {
		t.Fatalf("PUT: %d", code)
	}
	if code, p := a.do("POST", "/v1/admin/assets/uploads/"+str(slot, "upload_id")+"/complete", ed, ""); code != 409 || p["code"] != "upload_mismatch" {
		t.Errorf("complete with non-PNG bytes: %d %v", code, p)
	}
	if code, p := a.do("POST", "/v1/admin/assets/uploads/0193a1c2-0000-7000-8000-000000000000/complete", ed, ""); code != 409 || p["code"] != "upload_not_found" {
		t.Errorf("unknown upload: %d %v", code, p)
	}
}
