package model

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
)

// detectMediaContent detects if the request contains media data in either:
// - Form1: Plain base64 string as content (hasMedia=true, isOpenAIFormat=false)
// - Form2: OpenAI structured format with image_url, video_url, or input_audio (hasMedia=true, isOpenAIFormat=true)
func detectMediaContent(d D) (mediaType MediaType, isOpenAIFormat bool, msgs chatMessages, err error) {
	msgs, err = toChatMessages(d)
	if err != nil {
		return MediaTypeNone, false, chatMessages{}, fmt.Errorf("detect-media-content: chat message conversion: %w", err)
	}

	// Structured parts take precedence. In that format even a string that
	// happens to look like base64 remains text, regardless of turn order.
	for _, msg := range msgs.Messages {
		parts, _ := msg.Content.([]chatMessageContent)
		for _, cm := range parts {
			switch cm.Type {
			case "image_url", "video_url":
				return MediaTypeVision, true, msgs, nil
			case "input_audio":
				return MediaTypeAudio, true, msgs, nil
			}
		}
	}

	// Keep decoded bytes on the private message at the original index.
	for i, msg := range msgs.Messages {
		switch content := msg.Content.(type) {
		case []byte:
			if mt := mediaTypeFromMagicBytes(content); mt != MediaTypeNone {
				mediaType = mt
			}

		case string:
			if len(content) < 100 {
				continue
			}
			decoded, err := decodeBase64Media(content)
			if err != nil {
				continue
			}
			if mt := mediaTypeFromMagicBytes(decoded); mt != MediaTypeNone {
				msgs.Messages[i].Content = decoded
				mediaType = mt
			}
		}
	}

	return mediaType, false, msgs, nil
}

// convertPlainBase64ToBytes converts Form1 plain base64 string content to raw
// bytes. It uses copy-on-write so only messages containing decodable media are
// copied.
func convertPlainBase64ToBytes(d D, detected chatMessages) D {
	msgs, ok := d["messages"].([]D)
	if !ok {
		return d
	}

	var copied bool
	for i, msg := range msgs {
		if _, ok := msg["content"].(string); !ok {
			continue
		}
		decoded, ok := detected.Messages[i].Content.([]byte)
		if !ok {
			continue
		}
		if !copied {
			msgs = slices.Clone(msgs)
			d["messages"] = msgs
			copied = true
		}
		msgs[i] = cloneDocWithContent(msg, decoded)
	}

	return d
}

// toMediaMessage normalizes OpenAI structured multipart messages into Kronk's
// canonical internal shape. It produces ONE output message per input message,
// preserving:
//
//   - the original role (user, assistant, system, tool)
//   - the original order of parts within a message
//   - the multiplicity of text and media parts (multiple texts and multiple
//     media in a single message are all retained in original order)
//
// Output content shapes (per message):
//
//   - string                       — message had only text parts (joined)
//   - []byte                       — message had a single media part and no text
//   - []any of string and []byte   — message had interleaved text/media parts
//
// Media payloads are decoded and validated up front (decodeMediaData rejects
// empty payloads, bad base64, and unsupported magic bytes), so any malformed
// media surfaces here as a clear error rather than as a downstream
// "tokenization failed with code 1".
//
// This replaces the previous implementation, which used cross-message state
// to pair text and media across separate user turns. That approach silently
// dropped images, paired text from one message with media from another,
// collapsed every output to the user role, and could not represent multiple
// text or media parts in a single message. Only content is normalized; fields
// such as reasoning_content, tool_calls, and tool_call_id remain unchanged.
func toMediaMessage(d D, msgs chatMessages) (D, error) {
	original, err := coerceMessageSlice(d["messages"])
	if err != nil {
		return d, fmt.Errorf("normalize-media: messages: %w", err)
	}
	if len(original) != len(msgs.Messages) {
		return d, fmt.Errorf("normalize-media: got %d source messages and %d normalized messages", len(original), len(msgs.Messages))
	}

	docs := make([]D, 0, len(msgs.Messages))

	for i, msg := range msgs.Messages {
		role := msg.Role
		if role == "" {
			role = RoleUser
		}
		out := original[i].ShallowClone()
		out["role"] = role

		switch content := msg.Content.(type) {
		case nil:
			delete(out, "content")

		case string:
			out["content"] = content

		case []byte:
			out["content"] = content

		case []chatMessageContent:
			parts, err := normalizePartsFromOpenAI(content, i)
			if err != nil {
				return d, err
			}

			switch v := compactNormalizedParts(parts).(type) {
			case nil:
				delete(out, "content")
			default:
				out["content"] = v
			}
		}
		docs = append(docs, out)
	}

	d["messages"] = docs

	return d, nil
}

// normalizePartsFromOpenAI converts the typed multipart content of a single
// OpenAI-style message into an ordered slice where each element is either a
// string (text) or []byte (decoded media). Empty text parts are dropped.
func normalizePartsFromOpenAI(content []chatMessageContent, msgIdx int) ([]any, error) {
	parts := make([]any, 0, len(content))

	for j, cm := range content {
		switch cm.Type {
		case "text":
			if cm.Text == "" {
				continue
			}
			parts = append(parts, cm.Text)

		case "image_url":
			decoded, err := decodeMediaData(cm.ImageURL.URL)
			if err != nil {
				return nil, fmt.Errorf("normalize-media: message[%d].content[%d] image_url: %w", msgIdx, j, err)
			}
			parts = append(parts, decoded)

		case "video_url":
			decoded, err := decodeMediaData(cm.VideoURL.URL)
			if err != nil {
				return nil, fmt.Errorf("normalize-media: message[%d].content[%d] video_url: %w", msgIdx, j, err)
			}
			parts = append(parts, decoded)

		case "input_audio":
			decoded, err := decodeMediaData(cm.AudioData.Data)
			if err != nil {
				return nil, fmt.Errorf("normalize-media: message[%d].content[%d] input_audio: %w", msgIdx, j, err)
			}
			parts = append(parts, decoded)
		}
	}

	return parts, nil
}

// compactNormalizedParts collapses a parts slice to the simplest shape that
// can represent it without losing information:
//
//   - 0 parts          -> nil       (caller should omit the content key)
//   - all-text parts   -> string    (joined verbatim)
//   - 1 media-only     -> []byte
//   - mixed/multi      -> []any preserved as-is
func compactNormalizedParts(parts []any) any {
	if len(parts) == 0 {
		return nil
	}

	allText := true
	mediaCount := 0
	for _, p := range parts {
		switch p.(type) {
		case string:
			// still text
		case []byte:
			allText = false
			mediaCount++
		default:
			allText = false
		}
	}

	if allText {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.(string))
		}
		return b.String()
	}

	if len(parts) == 1 && mediaCount == 1 {
		return parts[0].([]byte)
	}

	return parts
}

func decodeBase64Media(data string) ([]byte, error) {
	if strings.HasPrefix(data, "http://") || strings.HasPrefix(data, "https://") {
		return nil, fmt.Errorf("decode-media-message: URLs are not supported, provide base64 encoded data")
	}

	if strings.HasPrefix(data, "data:") {
		if _, after, ok := strings.Cut(data, ";base64,"); ok {
			data = after
		}
	}

	if data == "" {
		return nil, fmt.Errorf("decode-media-message: empty media payload")
	}

	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, fmt.Errorf("decode-media-message: unable to decode base64 data: %w", err)
	}

	if len(decoded) == 0 {
		return nil, fmt.Errorf("decode-media-message: decoded media payload is empty")
	}

	return decoded, nil
}

func decodeMediaData(data string) ([]byte, error) {
	decoded, err := decodeBase64Media(data)
	if err != nil {
		return nil, err
	}

	if mt := mediaTypeFromMagicBytes(decoded); mt == MediaTypeNone {
		return nil, fmt.Errorf("decode-media-message: media payload does not match any supported image or audio format")
	}

	return decoded, nil
}

// mediaTypeFromMagicBytes inspects the first bytes of decoded media to identify
// supported image or audio container formats. Returns MediaTypeNone when the
// payload does not match any known signature.
func mediaTypeFromMagicBytes(decoded []byte) MediaType {
	if len(decoded) < 4 {
		return MediaTypeNone
	}

	// Vision formats: JPEG, PNG, GIF, WEBP.
	if decoded[0] == 0xFF && decoded[1] == 0xD8 && decoded[2] == 0xFF {
		return MediaTypeVision
	}
	if decoded[0] == 0x89 && decoded[1] == 'P' && decoded[2] == 'N' && decoded[3] == 'G' {
		return MediaTypeVision
	}
	if string(decoded[:3]) == "GIF" {
		return MediaTypeVision
	}
	if len(decoded) >= 12 && string(decoded[:4]) == "RIFF" && string(decoded[8:12]) == "WEBP" {
		return MediaTypeVision
	}

	// Audio formats: WAV, MP3, ID3, OGG, FLAC.
	if len(decoded) >= 12 && string(decoded[:4]) == "RIFF" && string(decoded[8:12]) == "WAVE" {
		return MediaTypeAudio
	}
	if decoded[0] == 0xFF && (decoded[1] == 0xFB || decoded[1] == 0xFA || decoded[1] == 0xF3 || decoded[1] == 0xF2) {
		return MediaTypeAudio
	}
	if string(decoded[:3]) == "ID3" {
		return MediaTypeAudio
	}
	if len(decoded) >= 4 && string(decoded[:4]) == "OggS" {
		return MediaTypeAudio
	}
	if len(decoded) >= 4 && string(decoded[:4]) == "fLaC" {
		return MediaTypeAudio
	}

	return MediaTypeNone
}
