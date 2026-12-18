package templaterules

import (
	"context"
	"errors"
)

const releaseTable = "template_release_yaml"

var releaseKey = Selection{"production", "1"}

func WriteReleaseYAML(ctx context.Context, path string, b []byte) (YAMLRecord, error) {
	return writeYAMLRecord(ctx, path, releaseTable, releaseKey, b, maxYAMLRuleBytes)
}
func ReadReleaseYAML(ctx context.Context, path, pin string) ([]byte, error) {
	if !shaFormat.MatchString(pin) {
		return nil, errors.New("frozen release requires an external SHA-256 pin")
	}
	db, err := open(path, false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err = schema(ctx, db, false); err != nil {
		return nil, err
	}
	b, row, err := lookupYAMLRecord(ctx, db, releaseTable, releaseKey, maxYAMLRuleBytes)
	if err == nil && row.SHA256 != pin {
		return nil, errors.New("frozen release differs from pinned digest")
	}
	return b, err
}
