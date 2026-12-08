package media

import (
	"errors"
	"testing"

	"github.com/doyley2000/cityrace/backend/internal/platform/httpx"
)

func TestCheck(t *testing.T) {
	cases := []struct {
		name string
		in   Upload
		code string
	}{
		{"jpeg photo", Upload{Kind: "challenge_photo", MimeType: "image/jpeg", Bytes: 2 << 20}, ""},
		{"heic evidence at the limit", Upload{Kind: "checkin_evidence", MimeType: "image/heic", Bytes: MaxPhotoBytes}, ""},
		{"too large", Upload{Kind: "challenge_photo", MimeType: "image/jpeg", Bytes: MaxPhotoBytes + 1}, "payload_too_large"},
		{"video as a photo", Upload{Kind: "challenge_photo", MimeType: "video/mp4", Bytes: 1}, "unsupported_media_type"},
		{"highlight clip", Upload{Kind: "highlight_clip", MimeType: "video/mp4", Bytes: 1}, "unsupported_media_type"},
		{"highlight clip as jpeg", Upload{Kind: "highlight_clip", MimeType: "image/jpeg", Bytes: 1}, "unsupported_media_type"},
	}
	for _, c := range cases {
		err := Check(c.in)
		var e *httpx.Error
		got := ""
		if errors.As(err, &e) {
			got = e.Code
		}
		if got != c.code {
			t.Errorf("%s: got %q (%v), want %q", c.name, got, err, c.code)
		}
	}
}
