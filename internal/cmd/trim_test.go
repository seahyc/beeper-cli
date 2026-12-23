package cmd

import "testing"

func TestTrimMessages(t *testing.T) {
	page := map[string]interface{}{"items": []interface{}{
		map[string]interface{}{"sortKey": "3"}, map[string]interface{}{"sortKey": "2"}, map[string]interface{}{"sortKey": "1"},
	}}
	trimMessages(page, 2)
	if len(page["items"].([]interface{})) != 2 || page["oldestCursor"] != "2" || page["hasMore"] != true {
		t.Fatalf("bad trim: %v", page)
	}
}
