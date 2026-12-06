package assets

import (
	"bytes"
	"net/http"
)

// mediaType is one accepted MIME type: the asset kind it belongs to, the
// largest upload allowed, the file extension used in storage keys, and a
// check of the first bytes of the file.
type mediaType struct {
	kind     string
	maxBytes int64
	ext      string
	sniff    func(head []byte) bool
}

const mb = 1 << 20

// mediaTypes is the upload allow-list. Anything else is 415.
var mediaTypes = map[string]mediaType{
	"image/jpeg":         {"image", 10 * mb, ".jpg", detected("image/jpeg")},
	"image/png":          {"image", 10 * mb, ".png", detected("image/png")},
	"image/webp":         {"image", 10 * mb, ".webp", detected("image/webp")},
	"audio/mp4":          {"audio", 50 * mb, ".m4a", isMP4},
	"audio/mpeg":         {"audio", 50 * mb, ".mp3", isMP3},
	"video/mp4":          {"video", 100 * mb, ".mp4", isMP4},
	"model/gltf-binary":  {"model_3d", 100 * mb, ".glb", prefix("glTF")},
	"model/vnd.usdz+zip": {"model_3d", 100 * mb, ".usdz", prefix("PK\x03\x04")},
	"application/json":   {"character_script", 1 * mb, ".json", isJSON},
}

func detected(want string) func([]byte) bool {
	return func(head []byte) bool { return http.DetectContentType(head) == want }
}

func prefix(p string) func([]byte) bool {
	return func(head []byte) bool { return bytes.HasPrefix(head, []byte(p)) }
}

// isMP4 matches the ISO base media "ftyp" box (MP4, M4A); net/http only
// recognises some brands.
func isMP4(head []byte) bool { return len(head) >= 8 && string(head[4:8]) == "ftyp" }

// isMP3 matches an ID3 tag or an MPEG audio frame sync.
func isMP3(head []byte) bool {
	return bytes.HasPrefix(head, []byte("ID3")) || (len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0)
}

func isJSON(head []byte) bool {
	t := bytes.TrimLeft(head, " \t\r\n\xef\xbb\xbf")
	return len(t) > 0 && (t[0] == '{' || t[0] == '[')
}
