package handler

import "testing"

func TestHasVideoSignature(t *testing.T) {
	for head, want := range map[string]bool{
		"\x00\x00\x00\x18ftypisom\x00\x00\x02\x00": true, // mp4, m4v
		"\x00\x00\x00\x08wide\x00\x00\x00\x00mdat": true, // old mov
		"\x1a\x45\xdf\xa3\x01\x00\x00\x00":         true, // mkv, webm
		"RIFF\x00\x10\x00\x00AVI LIST":             true,
		"FLV\x01\x05\x00\x00\x00\x09":              true,
		string(asfHeader):                          true, // wmv
		"RIFF\x00\x10\x00\x00WAVEfmt ":             false,
		"#EXTM3U\nhttp://a":                        false,
		"[playlist]\nFile1":                        false,
		"<?xml version=\"1":                        false,
		"http://127.0.0.1":                         false,
		"\x00\x00\x00\x18ftyp":                     false, // cut short
		"":                                         false,
	} {
		if got := hasVideoSignature([]byte(head)); got != want {
			t.Errorf("%q: got %v, want %v", head, got, want)
		}
	}
}
