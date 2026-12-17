package fineassets

import (
	"context"
	"errors"
	"testing"
)

type failingProvider struct{ calls []string }

func (p *failingProvider) Search(_ context.Context, topic string, n int) ([]Acquired, error) {
	p.calls = append(p.calls, topic)
	return nil, errors.New("offline")
}

func TestAutomaticAcquisitionPrivacyAndFallback(t *testing.T) {
	p := &failingProvider{}
	q := []Query{{Start: 0, End: 90, Text: "张三的私人账户123456和美债"}, {Start: 180, End: 270, Text: "天气晴朗"}}
	l, log, err := Acquire(context.Background(), p, q, Library{})
	if err != nil || len(l.Assets) != 0 || len(log) != 1 || len(p.calls) != 1 || p.calls[0] != "United States Treasury building" || log[0].Status != "provider_unavailable" {
		t.Fatal(l, log, p.calls, err)
	}
	p.calls = nil
	_, _, err = Acquire(context.Background(), p, q[1:], Library{})
	if err != nil || len(p.calls) != 0 {
		t.Fatal("unknown private topic sent to provider", p.calls, err)
	}
}
