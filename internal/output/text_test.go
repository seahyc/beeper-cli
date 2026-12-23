package output

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	var v interface{}
	json.Unmarshal([]byte(`{"items":[{"id":"9","chatID":"!c","senderName":"A","isSender":true,"timestamp":"2026-01-02T03:04:00Z","text":"hi\nthere","attachments":[{"id":"mxc://x","type":"img"}]}],"hasMore":true,"oldestCursor":"7"}`), &v)
	got, ok := Text(v)
	if !ok {
		t.Fatal("not rendered")
	}
	for _, want := range []string{"A (me): hi / there [img mxc://x] (id=9)", "--cursor 7"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if _, ok := Text(map[string]interface{}{"success": true}); ok {
		t.Error("non-list response must stay JSON")
	}
}
