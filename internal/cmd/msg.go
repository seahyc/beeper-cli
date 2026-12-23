package cmd

import (
	"fmt"
	"html"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yjwong/beeper-cli/internal/api"
	"github.com/yjwong/beeper-cli/internal/output"
)

var msgCmd = &cobra.Command{
	Use:   "msg",
	Short: "Message commands",
}

// encodeChatID URL-encodes a chat ID for use in URL paths.
// Beeper chat IDs contain '!' and ':' which must be percent-encoded.
func encodeChatID(id string) string {
	return url.PathEscape(id)
}

type localMediaMetadata struct {
	FileName string
	MimeType string
	Width    int
	Height   int
}

func sniffLocalMediaMetadata(filePath string) (*localMediaMetadata, error) {
	meta := &localMediaMetadata{
		FileName: filepath.Base(filePath),
		MimeType: mime.TypeByExtension(strings.ToLower(filepath.Ext(filePath))),
	}

	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	header := make([]byte, 512)
	n, err := f.Read(header)
	if err != nil && err.Error() != "EOF" {
		return nil, err
	}
	header = header[:n]

	if detected := http.DetectContentType(header); detected != "" && detected != "application/octet-stream" {
		meta.MimeType = detected
	}
	if meta.MimeType == "" {
		meta.MimeType = "application/octet-stream"
	}

	if _, err := f.Seek(0, 0); err == nil {
		if cfg, _, err := image.DecodeConfig(f); err == nil {
			meta.Width = cfg.Width
			meta.Height = cfg.Height
		}
	}

	return meta, nil
}

var msgListCmd = &cobra.Command{
	Use:   "list <chatID>",
	Short: "List messages in a chat",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient(getBaseURL())
		params := url.Values{}
		if v, _ := cmd.Flags().GetInt("limit"); v > 0 {
			params.Set("limit", fmt.Sprintf("%d", v))
		}
		if v, _ := cmd.Flags().GetString("cursor"); v != "" {
			params.Set("cursor", v)
		}
		if v, _ := cmd.Flags().GetString("direction"); v != "" {
			params.Set("direction", v)
		}
		path := fmt.Sprintf("/v1/chats/%s/messages", encodeChatID(args[0]))
		if len(params) > 0 {
			path += "?" + params.Encode()
		}
		var result map[string]interface{}
		if err := client.Get(path, &result); err != nil {
			output.Fatal("API_ERROR", err)
		}
		if limit, _ := cmd.Flags().GetInt("limit"); limit > 0 {
			if direction, _ := cmd.Flags().GetString("direction"); direction != "after" {
				trimMessages(result, limit)
			}
		}
		output.JSON(result)
	},
}

// trimMessages applies --limit, which the Desktop API ignores for message
// lists. Items arrive newest first, so the cursor moves to the oldest one kept.
func trimMessages(page map[string]interface{}, limit int) {
	items, ok := page["items"].([]interface{})
	if !ok || len(items) <= limit {
		return
	}
	last, ok := items[limit-1].(map[string]interface{})
	if !ok {
		return
	}
	cursor, ok := last["sortKey"].(string)
	if !ok || cursor == "" {
		return
	}
	page["items"] = items[:limit]
	page["hasMore"] = true
	page["oldestCursor"] = cursor
}

var msgSendCmd = &cobra.Command{
	Use:   "send <chatID>",
	Short: "Send a message",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient(getBaseURL())
		text, _ := cmd.Flags().GetString("text")
		filePath, _ := cmd.Flags().GetString("file")
		replyTo, _ := cmd.Flags().GetString("reply-to")
		disappearAfter, _ := cmd.Flags().GetString("disappear-after")

		if dry, _ := cmd.Flags().GetBool("dry-run"); dry {
			preview, err := sendPreview(client, getBaseURL(), args[0], text, filePath, replyTo, disappearAfter)
			if err != nil {
				output.Fatal("DRY_RUN_ERROR", err)
			}
			output.JSON(preview)
			return
		}

		body := map[string]interface{}{}
		if text != "" {
			body["text"] = text
		}
		if replyTo != "" {
			body["replyToMessageID"] = replyTo
		}

		if filePath != "" {
			localMeta, err := sniffLocalMediaMetadata(filePath)
			if err != nil {
				output.Fatal("VALIDATION_ERROR", fmt.Errorf("failed to inspect media file: %w", err))
			}

			var uploadResult struct {
				UploadID string  `json:"uploadID"`
				FileName string  `json:"fileName"`
				MimeType string  `json:"mimeType"`
				Width    int     `json:"width"`
				Height   int     `json:"height"`
				Duration float64 `json:"duration"`
			}
			if err := client.UploadFile("/v1/assets/upload", filePath, &uploadResult); err != nil {
				output.Fatal("UPLOAD_ERROR", err)
			}

			attachment := map[string]interface{}{
				"uploadID": uploadResult.UploadID,
			}

			fileName := uploadResult.FileName
			if fileName == "" {
				fileName = localMeta.FileName
			}
			if fileName != "" {
				attachment["fileName"] = fileName
			}

			mimeType := uploadResult.MimeType
			if mimeType == "" || mimeType == "application/octet-stream" {
				mimeType = localMeta.MimeType
			}
			if mimeType != "" {
				attachment["mimeType"] = mimeType
			}

			width := uploadResult.Width
			height := uploadResult.Height
			if width <= 0 || height <= 0 {
				width = localMeta.Width
				height = localMeta.Height
			}
			if width > 0 || height > 0 {
				attachment["size"] = map[string]int{"width": width, "height": height}
			}
			if v, _ := cmd.Flags().GetString("attach-type"); v != "" {
				attachment["type"] = v
			}
			if v, _ := cmd.Flags().GetString("filename"); v != "" {
				attachment["fileName"] = v
			}
			if v, _ := cmd.Flags().GetString("mime"); v != "" {
				attachment["mimeType"] = v
			}
			body["attachment"] = attachment
		}

		if len(body) == 0 {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("--text or --file is required"))
		}

		if disappearAfter != "" {
			result, err := sendMessageWithDisappearingTimer(client, args[0], body, disappearAfter)
			if err != nil {
				if isValidationError(err) {
					output.Fatal("VALIDATION_ERROR", err)
				}
				output.Fatal("API_ERROR", err)
			}
			output.JSON(result)
			return
		}

		result, err := sendMessage(client, args[0], body)
		if err != nil {
			output.Fatal("API_ERROR", err)
		}
		output.JSON(result)
	},
}

func sendMessage(client *api.Client, chatID string, body map[string]interface{}) (interface{}, error) {
	path := fmt.Sprintf("/v1/chats/%s/messages", encodeChatID(chatID))
	var result interface{}
	if err := client.Post(path, body, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func sendMessageWithDisappearingTimer(client *api.Client, chatID string, body map[string]interface{}, rawDuration string) (map[string]interface{}, error) {
	seconds, err := parseExpirySeconds(rawDuration)
	if err != nil {
		return nil, asValidationError(err)
	}

	chat, err := getChat(client, chatID)
	if err != nil {
		return nil, err
	}
	if err := validateChatExpiry(chat, seconds); err != nil {
		return nil, asValidationError(err)
	}

	previous := chatExpirySeconds(chat)
	setResult, err := setChatExpiry(client, chatID, &seconds)
	if err != nil {
		return nil, err
	}

	message, sendErr := sendMessage(client, chatID, body)
	restoreResult, restoreErr := setChatExpiry(client, chatID, previous)
	if sendErr != nil {
		if restoreErr != nil {
			return nil, fmt.Errorf("send failed after setting disappearing timer, and restore failed: send=%v restore=%v", sendErr, restoreErr)
		}
		return nil, sendErr
	}

	response := map[string]interface{}{
		"message": message,
		"disappearing": map[string]interface{}{
			"requestedSeconds": seconds,
			"previousSeconds":  expiryValue(previous),
			"setResult":        setResult,
			"restoreResult":    restoreResult,
		},
	}
	if restoreErr != nil {
		response["warning"] = fmt.Sprintf("message sent, but failed to restore previous disappearing timer: %v", restoreErr)
	}
	return response, nil
}

var msgEditCmd = &cobra.Command{
	Use:   "edit <chatID> <msgID>",
	Short: "Edit a message",
	Args:  cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient(getBaseURL())
		text, _ := cmd.Flags().GetString("text")
		if text == "" {
			output.Fatal("VALIDATION_ERROR", fmt.Errorf("--text is required"))
		}
		path := fmt.Sprintf("/v1/chats/%s/messages/%s", encodeChatID(args[0]), url.PathEscape(args[1]))
		body := map[string]interface{}{"text": text}
		var result interface{}
		if err := client.Put(path, body, &result); err != nil {
			output.Fatal("API_ERROR", err)
		}
		output.JSON(result)
	},
}

var msgDeleteCmd = &cobra.Command{
	Use:     "delete <chatID> <msgID>",
	Aliases: []string{"del", "rm"},
	Short:   "Delete a message",
	Args:    cobra.ExactArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient(getBaseURL())
		path := fmt.Sprintf("/v1/chats/%s/messages/%s", encodeChatID(args[0]), url.PathEscape(args[1]))
		var result interface{}
		if err := client.Delete(path, &result); err != nil {
			output.Fatal("API_ERROR", err)
		}
		if result == nil {
			result = map[string]interface{}{
				"success":   true,
				"chatID":    args[0],
				"messageID": args[1],
			}
		}
		output.JSON(result)
	},
}

var msgSearchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Search messages",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient(getBaseURL())
		if local, _ := cmd.Flags().GetBool("local"); local {
			result, err := runLocalMessageSearch(cmd, client, args[0])
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			output.JSON(result)
			return
		}

		params := url.Values{}
		params.Set("query", args[0])
		if v, _ := cmd.Flags().GetString("chat"); v != "" {
			params.Set("chatID", v)
		}
		if v, _ := cmd.Flags().GetString("account"); v != "" {
			params.Set("accountID", v)
		}
		if v, _ := cmd.Flags().GetString("chat-type"); v != "" {
			params.Set("chatType", v)
		}
		if v, _ := cmd.Flags().GetString("sender"); v != "" {
			params.Set("senderID", v)
		}
		if v, _ := cmd.Flags().GetBool("media"); v {
			params.Set("hasMedia", "true")
		}
		if v, _ := cmd.Flags().GetString("after"); v != "" {
			params.Set("after", v)
		}
		if v, _ := cmd.Flags().GetString("before"); v != "" {
			params.Set("before", v)
		}
		if v, _ := cmd.Flags().GetInt("limit"); v > 0 {
			params.Set("limit", fmt.Sprintf("%d", v))
		}
		if v, _ := cmd.Flags().GetString("cursor"); v != "" {
			params.Set("cursor", v)
		}
		if v, _ := cmd.Flags().GetString("direction"); v != "" {
			params.Set("direction", v)
		}
		if v, _ := cmd.Flags().GetBool("exclude-low-priority"); v {
			params.Set("excludeLowPriority", "true")
		}
		if v, _ := cmd.Flags().GetBool("muted"); v {
			params.Set("muted", "true")
		}
		path := "/v1/messages/search?" + params.Encode()
		var result interface{}
		if err := client.Get(path, &result); err != nil {
			chatID, _ := cmd.Flags().GetString("chat")
			if chatID != "" && strings.Contains(err.Error(), "VALIDATION_ERROR") {
				result, err := runLocalMessageSearch(cmd, client, args[0])
				if err != nil {
					output.Fatal("API_ERROR", err)
				}
				output.JSON(result)
				return
			}
			output.Fatal("API_ERROR", err)
		}
		if chatID, _ := cmd.Flags().GetString("chat"); chatID != "" && !messageSearchResultScoped(result, chatID) {
			result, err := runLocalMessageSearch(cmd, client, args[0])
			if err != nil {
				output.Fatal("API_ERROR", err)
			}
			output.JSON(result)
			return
		}
		output.JSON(result)
	},
}

func runLocalMessageSearch(cmd *cobra.Command, client *api.Client, query string) (map[string]interface{}, error) {
	chatID, _ := cmd.Flags().GetString("chat")
	if chatID == "" {
		return nil, fmt.Errorf("--local requires --chat")
	}

	limit, _ := cmd.Flags().GetInt("limit")
	if limit <= 0 {
		limit = 20
	}
	pageSize, _ := cmd.Flags().GetInt("page-size")
	if pageSize <= 0 {
		pageSize = 100
	}
	pages, _ := cmd.Flags().GetInt("pages")
	if pages <= 0 {
		pages = 10
	}
	cursor, _ := cmd.Flags().GetString("cursor")
	direction, _ := cmd.Flags().GetString("direction")
	if direction == "" {
		direction = "before"
	}
	mediaOnly, _ := cmd.Flags().GetBool("media")

	items := []interface{}{}
	searchedPages := 0
	hasMore := false
	var newestCursor, oldestCursor string

	for searchedPages < pages && len(items) < limit {
		params := url.Values{}
		params.Set("limit", fmt.Sprintf("%d", pageSize))
		params.Set("direction", direction)
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		path := fmt.Sprintf("/v1/chats/%s/messages?%s", encodeChatID(chatID), params.Encode())
		var page map[string]interface{}
		if err := client.Get(path, &page); err != nil {
			return nil, err
		}
		searchedPages++

		pageItems, _ := page["items"].([]interface{})
		for _, item := range pageItems {
			message, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if mediaOnly && !messageHasMedia(message) {
				continue
			}
			if messageMatchesQuery(message, query) {
				items = append(items, item)
				if len(items) >= limit {
					break
				}
			}
		}

		hasMore, _ = page["hasMore"].(bool)
		newestCursor, _ = page["newestCursor"].(string)
		oldestCursor, _ = page["oldestCursor"].(string)
		if !hasMore {
			break
		}
		nextCursor := oldestCursor
		if direction == "after" {
			nextCursor = newestCursor
		}
		if nextCursor == "" || nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}

	return map[string]interface{}{
		"mode":          "local",
		"query":         query,
		"chatID":        chatID,
		"items":         items,
		"hasMore":       hasMore,
		"newestCursor":  newestCursor,
		"oldestCursor":  oldestCursor,
		"searchedPages": searchedPages,
		"pageSize":      pageSize,
		"limit":         limit,
	}, nil
}

func messageMatchesQuery(message map[string]interface{}, query string) bool {
	needle := normalizeMessageSearchText(query)
	if needle == "" {
		return true
	}
	return strings.Contains(normalizeMessageSearchText(messageSearchHaystack(message)), needle)
}

func messageSearchHaystack(message map[string]interface{}) string {
	parts := []string{}
	for _, key := range []string{"text", "senderName", "senderID", "type"} {
		if v, ok := message[key].(string); ok {
			parts = append(parts, v)
		}
	}
	if attachments, ok := message["attachments"].([]interface{}); ok {
		for _, raw := range attachments {
			attachment, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			for _, key := range []string{"fileName", "mimeType", "type"} {
				if v, ok := attachment[key].(string); ok {
					parts = append(parts, v)
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

func normalizeMessageSearchText(s string) string {
	s = html.UnescapeString(s)
	replacer := strings.NewReplacer(
		"<br>", "\n",
		"<br/>", "\n",
		"<br />", "\n",
		"</p>", "\n",
		"<p>", "\n",
		"&nbsp;", " ",
	)
	return strings.ToLower(replacer.Replace(s))
}

func messageHasMedia(message map[string]interface{}) bool {
	attachments, ok := message["attachments"].([]interface{})
	return ok && len(attachments) > 0
}

func messageSearchResultScoped(result interface{}, chatID string) bool {
	resultMap, ok := result.(map[string]interface{})
	if !ok {
		return true
	}
	items, ok := resultMap["items"].([]interface{})
	if !ok {
		return true
	}
	for _, raw := range items {
		item, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		itemChatID, _ := item["chatID"].(string)
		if itemChatID != "" && itemChatID != chatID {
			return false
		}
	}
	return true
}

var msgReactCmd = &cobra.Command{
	Use:   "react <chatID> <msgID> <emoji>",
	Short: "React to a message",
	Args:  cobra.ExactArgs(3),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient(getBaseURL())
		path := fmt.Sprintf("/v1/chats/%s/messages/%s/reactions", encodeChatID(args[0]), url.PathEscape(args[1]))
		body := map[string]interface{}{"reactionKey": args[2]}
		var result interface{}
		if err := client.Post(path, body, &result); err != nil {
			output.Fatal("API_ERROR", err)
		}
		output.JSON(result)
	},
}

var msgUnreactCmd = &cobra.Command{
	Use:   "unreact <chatID> <msgID> <emoji>",
	Short: "Remove reaction from a message",
	Args:  cobra.ExactArgs(3),
	Run: func(cmd *cobra.Command, args []string) {
		client := api.NewClient(getBaseURL())
		path := fmt.Sprintf("/v1/chats/%s/messages/%s/reactions", encodeChatID(args[0]), url.PathEscape(args[1]))
		body := map[string]interface{}{"reactionKey": args[2]}
		var result interface{}
		if err := client.DeleteWithBody(path, body, &result); err != nil {
			output.Fatal("API_ERROR", err)
		}
		output.JSON(result)
	},
}

func init() {
	msgListCmd.Flags().Int("limit", 0, "Max results")
	msgListCmd.Flags().String("cursor", "", "Pagination cursor")
	msgListCmd.Flags().String("direction", "", "Pagination direction (before|after)")

	msgSendCmd.Flags().String("text", "", "Message text")
	msgSendCmd.Flags().Bool("dry-run", false, "Show the chat, account and content, then stop without sending")
	msgSendCmd.Flags().String("file", "", "File path to upload and attach")
	msgSendCmd.Flags().String("reply-to", "", "Message ID to reply to")
	msgSendCmd.Flags().String("attach-type", "", "Attachment type override")
	msgSendCmd.Flags().String("filename", "", "Override attachment filename")
	msgSendCmd.Flags().String("mime", "", "Override attachment MIME type")
	msgSendCmd.Flags().String("disappear-after", "", "Send under a disappearing-message timer, then restore the previous chat timer (seconds or duration like 24h)")

	msgEditCmd.Flags().String("text", "", "New message text")

	msgSearchCmd.Flags().String("chat", "", "Filter by chat ID")
	msgSearchCmd.Flags().String("account", "", "Filter by account ID")
	msgSearchCmd.Flags().String("chat-type", "", "Filter by chat type")
	msgSearchCmd.Flags().String("sender", "", "Filter by sender ID")
	msgSearchCmd.Flags().Bool("media", false, "Only messages with media")
	msgSearchCmd.Flags().String("after", "", "Messages after timestamp")
	msgSearchCmd.Flags().String("before", "", "Messages before timestamp")
	msgSearchCmd.Flags().Int("limit", 0, "Max results")
	msgSearchCmd.Flags().String("cursor", "", "Pagination cursor")
	msgSearchCmd.Flags().String("direction", "", "Pagination direction")
	msgSearchCmd.Flags().Bool("exclude-low-priority", false, "Exclude low priority")
	msgSearchCmd.Flags().Bool("muted", false, "Only muted chats")
	msgSearchCmd.Flags().Bool("local", false, "Search by scanning chat history; requires --chat")
	msgSearchCmd.Flags().Int("pages", 10, "Max history pages to scan for local search/API fallback")
	msgSearchCmd.Flags().Int("page-size", 100, "Messages per page for local search/API fallback")

	msgCmd.AddCommand(msgListCmd, msgSendCmd, msgEditCmd, msgDeleteCmd, msgSearchCmd, msgReactCmd, msgUnreactCmd)
}
