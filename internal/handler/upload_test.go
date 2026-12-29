package handler

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestHasVideoSignature(t *testing.T) {
	cases := []struct {
		head string
		size int64
		want bool
	}{
		{"\x00\x00\x00\x18ftypisom\x00\x00\x02\x00", 1024, true}, // mp4, m4v
		{"\x00\x00\x00\x08wide\x00\x00\x00\x00mdat", 1024, true}, // old mov
		{"\x1a\x45\xdf\xa3\x01\x00\x00\x00", 1024, true},         // mkv, webm
		{"RIFF\x00\x10\x00\x00AVI LIST", 1024, true},
		{"FLV\x01\x05\x00\x00\x00\x09", 1024, true},
		{string(asfHeader), 1024, true}, // wmv
		{"RIFF\x00\x10\x00\x00WAVEfmt ", 1024, false},
		{"#EXTM3U\nhttp://a", 1024, false},
		{"[playlist]\nFile1", 1024, false},
		{"<?xml version=\"1", 1024, false},
		{"http://127.0.0.1", 1024, false},
		{"\x00\x00\x00\x18ftyp", 1024, false}, // cut short
		{"", 1024, false},
		// A text playlist whose bytes 4-8 spell a box type: its first four
		// bytes ("#abc") form an absurd box size, so it is rejected whatever the
		// (capped) upload size.
		{"#abcftypisom\x00\x00\x02\x00", 64, false},
		{"#abcftypisom\x00\x00\x02\x00", maxUploadBytes, false},
		// A genuine small ftyp box whose declared size exceeds the file.
		{"\x00\x10\x00\x00ftypisom\x00\x00\x02\x00", 64, false},
	}
	for _, c := range cases {
		if got := hasVideoSignature([]byte(c.head), c.size); got != c.want {
			t.Errorf("%q (size %d): got %v, want %v", c.head, c.size, got, c.want)
		}
	}
}

// box builds an ISO-BMFF box with the given type and body.
func box(typ string, body []byte) []byte {
	b := make([]byte, 8+len(body))
	binary.BigEndian.PutUint32(b[:4], uint32(8+len(body)))
	copy(b[4:8], typ)
	copy(b[8:], body)
	return b
}

func referenceMovie() []byte {
	rdrf := box("rdrf", append([]byte{0, 0, 0, 0, 'u', 'r', 'l', ' '}, []byte("http://127.0.0.1:18931/ref1.mov\x00")...))
	moov := box("moov", append(box("mvhd", make([]byte, 100)), box("rmra", box("rmda", rdrf))...))
	return append(box("ftyp", []byte("qt  \x00\x00\x00\x00qt  ")), moov...)
}

func TestIsReferenceMovie(t *testing.T) {
	plainMovie := append(box("ftyp", []byte("qt  \x00\x00\x00\x00qt  ")), box("moov", box("mvhd", make([]byte, 100)))...)
	// A moov that follows a large mdat, so the walker must seek past the body.
	moovLast := append(box("ftyp", []byte("isom\x00\x00\x02\x00isom")),
		append(box("mdat", bytes.Repeat([]byte("rmra"), 64)), // "rmra" bytes in mdat must not trip it
			box("moov", box("rmra", box("rmda", box("rdrf", []byte("\x00\x00\x00\x00url http://x\x00")))))...)...)

	cases := []struct {
		name string
		data []byte
		want bool
	}{
		{"reference movie", referenceMovie(), true},
		{"plain movie", plainMovie, false},
		{"reference moov after mdat", moovLast, true},
		{"rmra bytes only inside mdat", append(box("ftyp", []byte("isom\x00\x00\x02\x00isom")), box("mdat", bytes.Repeat([]byte("rmra"), 64))...), false},
		{"non-iso (mkv)", []byte("\x1a\x45\xdf\xa3\x01\x00\x00\x00abcdefgh"), false},
		{"truncated", []byte("\x00\x00\x00"), false},
	}
	for _, c := range cases {
		if got := isReferenceMovie(bytes.NewReader(c.data), int64(len(c.data))); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
