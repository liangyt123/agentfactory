package main

import (
	"encoding/json"
	"testing"
)

func TestAutoWindow(t *testing.T) {
	samples := make([]int, 36)
	for i := range samples {
		samples[i] = i * 10
	}
	raw := []byte(`{"scenes":[[10,12,"a"],[115,116,"b"],[310,315,"c"]],"actions":[[],["contrast"],[]],"shot_comparison":[{},{},{}],"captions":[[5,7,"a"],[119,122,"b"]],"joins":[[118,119]],"quality":{"status":"verified"},"review_requirements":["keep"]}`)
	w, err := visualWindow(raw, samples, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Scenes []struct {
			Scene   int
			Actions []string
		}
		Sampled         []int
		Captions, Joins []json.RawMessage
		Rules           []string `json:"review_requirements"`
	}
	if json.Unmarshal(w, &got) != nil || len(got.Scenes) != 1 || got.Scenes[0].Scene != 1 || got.Scenes[0].Actions[0] != "contrast" || len(got.Sampled) != 12 || len(got.Captions) != 1 || len(got.Joins) != 1 || len(got.Rules) != 1 {
		t.Fatal(string(w))
	}
	if _, err = visualWindow([]byte(`{"scenes":[[]],"actions":[[]],"shot_comparison":[{}]}`), samples, 0, 1); err == nil {
		t.Fatal("invalid scene accepted")
	}
}
