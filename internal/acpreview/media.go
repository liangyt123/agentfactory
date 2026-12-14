package acpreview

import (
	"errors"
	"fmt"
)

const maxMediaBytes = 6 << 20

type Attachment struct {
	Role  string
	Type  string
	Bytes []byte
}

func validateMedia(media []Attachment) error {
	if len(media) > 32 {
		return errors.New("ACP media count exceeds budget")
	}
	total := 0
	for _, a := range media {
		if len(a.Bytes) == 0 || len(a.Bytes) > 4<<20 || len(a.Role) == 0 || len(a.Role) > 160 {
			return errors.New("ACP media attachment exceeds budget")
		}
		total += len(a.Bytes)
		if total > maxMediaBytes {
			return errors.New("ACP media total exceeds budget")
		}
		if a.Type != "image/jpeg" && a.Type != "audio/wav" {
			return fmt.Errorf("ACP unsupported media type %q", a.Type)
		}
	}
	return nil
}
