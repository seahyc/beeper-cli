package output

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Format is "json" (default) or "text".
var Format = "json"

type textItem struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	AccountID       string `json:"accountID"`
	ChatID          string `json:"chatID"`
	Type            string `json:"type"`
	UnreadCount     int    `json:"unreadCount"`
	LastActivity    string `json:"lastActivity"`
	Timestamp       string `json:"timestamp"`
	SenderName      string `json:"senderName"`
	SenderID        string `json:"senderID"`
	IsSender        bool   `json:"isSender"`
	IsDeleted       bool   `json:"isDeleted"`
	Text            string `json:"text"`
	LinkedMessageID string `json:"linkedMessageID"`
	Attachments     []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		FileName string `json:"fileName"`
	} `json:"attachments"`
	Reactions []struct {
		ReactionKey string `json:"reactionKey"`
	} `json:"reactions"`
}

// Text renders a list response (messages or chats) one item per line. It
// reports false for anything else, which the caller prints as JSON.
func Text(v interface{}) (string, bool) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", false
	}
	var page struct {
		Items        *[]textItem `json:"items"`
		HasMore      bool        `json:"hasMore"`
		OldestCursor string      `json:"oldestCursor"`
	}
	if json.Unmarshal(raw, &page) != nil || page.Items == nil {
		return "", false
	}
	var b strings.Builder
	lastChat := ""
	mixed := false
	for _, it := range *page.Items {
		if it.ChatID != "" && it.ChatID != (*page.Items)[0].ChatID {
			mixed = true
		}
	}
	for _, it := range *page.Items {
		if it.Title != "" { // a chat
			fmt.Fprintf(&b, "%s  %s  (%s, %s, unread %d, %s)\n", it.ID, oneLine(it.Title), it.AccountID, it.Type, it.UnreadCount, shortTime(it.LastActivity))
			continue
		}
		if mixed && it.ChatID != lastChat {
			fmt.Fprintf(&b, "# chat %s\n", it.ChatID)
			lastChat = it.ChatID
		}
		sender := it.SenderName
		if sender == "" {
			sender = it.SenderID
		}
		if it.IsSender {
			sender += " (me)"
		}
		body := oneLine(it.Text)
		if it.IsDeleted {
			body = "(deleted)"
		}
		for _, a := range it.Attachments {
			name := a.FileName
			if name == "" {
				name = a.Type
			}
			body += fmt.Sprintf(" [%s %s]", name, a.ID)
		}
		for _, r := range it.Reactions {
			body += " +" + r.ReactionKey
		}
		ref := "id=" + it.ID
		if it.LinkedMessageID != "" {
			ref += " reply_to=" + it.LinkedMessageID
		}
		fmt.Fprintf(&b, "[%s] %s: %s (%s)\n", shortTime(it.Timestamp), sender, strings.TrimSpace(body), ref)
	}
	if page.HasMore {
		fmt.Fprintf(&b, "# more available: --cursor %s --direction before\n", page.OldestCursor)
	}
	return b.String(), true
}

func oneLine(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), "\n", " / ")
}

func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}
