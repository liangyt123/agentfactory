package acpreview

import "testing"

func TestMediaBudget(t *testing.T) {
	valid := Attachment{Role: "source", Type: "audio/wav", Bytes: []byte{1}}
	if err := validateMedia([]Attachment{valid}); err != nil {
		t.Fatal(err)
	}
	for _, media := range [][]Attachment{
		{{Role: "source", Type: "video/mp4", Bytes: []byte{1}}},
		{{Role: "source", Type: "audio/wav"}},
		{{Type: "image/jpeg", Bytes: []byte{1}}},
		{{Role: "source", Type: "audio/wav", Bytes: make([]byte, 4<<20+1)}},
		{{Role: "source", Type: "audio/wav", Bytes: make([]byte, 4<<20)}, {Role: "image", Type: "image/jpeg", Bytes: make([]byte, 3<<20)}},
		make([]Attachment, 33),
	} {
		if err := validateMedia(media); err == nil {
			t.Fatal("accepted invalid or oversized evidence")
		}
	}
}
