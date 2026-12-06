package assets

import "testing"

func TestSniff(t *testing.T) {
	jpeg := []byte("\xFF\xD8\xFF\xE0\x00\x10JFIF\x00")
	cases := []struct {
		mime string
		head string
		want bool
	}{
		{"image/jpeg", string(jpeg), true},
		{"image/png", string(jpeg), false},
		{"image/webp", "RIFF\x00\x00\x00\x00WEBPVP8 ", true},
		{"audio/mp4", "\x00\x00\x00\x20ftypM4A \x00\x00\x00\x00", true},
		{"audio/mp4", "ID3\x04", false},
		{"audio/mpeg", "ID3\x04\x00", true},
		{"audio/mpeg", "\xFF\xFB\x90\x00", true},
		{"audio/mpeg", "\x00\x00", false},
		{"video/mp4", "\x00\x00\x00\x18ftypisom", true},
		{"model/gltf-binary", "glTF\x02\x00\x00\x00", true},
		{"model/vnd.usdz+zip", "PK\x03\x04", true},
		{"application/json", "\xef\xbb\xbf  {\"a\":1}", true},
		{"application/json", "  ", false},
	}
	for _, c := range cases {
		if got := mediaTypes[c.mime].sniff([]byte(c.head)); got != c.want {
			t.Errorf("%s %q: got %v", c.mime, c.head, got)
		}
	}
}
