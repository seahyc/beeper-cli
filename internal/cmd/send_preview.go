package cmd

import (
	"fmt"
	"os"

	"github.com/yjwong/beeper-cli/internal/api"
)

// sendPreview describes what `msg send` would do. It only reads.
func sendPreview(client *api.Client, target, chatID, text, filePath, replyTo, disappearAfter string) (map[string]interface{}, error) {
	if text == "" && filePath == "" {
		return nil, fmt.Errorf("nothing to send: give --text or --file")
	}
	var chat map[string]interface{}
	if err := client.Get("/v1/chats/"+encodeChatID(chatID), &chat); err != nil {
		return nil, err
	}
	preview := map[string]interface{}{
		"dry_run":   true,
		"sent":      false,
		"target":    target,
		"chat_id":   chatID,
		"chat":      chat["title"],
		"chat_type": chat["type"],
		"account":   chat["accountID"],
		"text":      text,
	}
	if filePath != "" {
		info, err := os.Stat(filePath)
		if err != nil {
			return nil, err
		}
		preview["file"] = map[string]interface{}{"path": filePath, "bytes": info.Size()}
	}
	if replyTo != "" {
		preview["reply_to"] = replyTo
	}
	if disappearAfter != "" {
		preview["disappear_after"] = disappearAfter
	}
	return preview, nil
}
