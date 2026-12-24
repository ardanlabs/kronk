package model

import (
	"encoding/base64"
	"fmt"
	"maps"
	"reflect"
	"strings"
)

// D represents a generic docment of fields and values.
type D map[string]any

// Clone creates a copy of the document. Mutable JSON maps and slices are cloned
// recursively so callers can reuse a request after submitting it. Byte slices
// are shared as immutable media payloads; scalar values are shared by value.
func (d D) Clone() D {
	clone := make(D, len(d))
	for k, v := range d {
		clone[k] = cloneDocumentValue(v)
	}
	return clone
}

func cloneDocumentValue(v any) any {
	switch val := v.(type) {
	case D:
		return val.Clone()
	case map[string]any:
		return D(val).Clone()
	case []D:
		s := make([]D, len(val))
		for i, item := range val {
			s[i] = item.Clone()
		}
		return s
	case []map[string]any:
		s := make([]map[string]any, len(val))
		for i, item := range val {
			s[i] = D(item).Clone()
		}
		return s
	case []any:
		// Normalized multipart content and arbitrary template kwargs can carry
		// mutable JSON containers inside []any. Clone those containers while
		// continuing to share []byte media payloads as immutable values.
		s := make([]any, len(val))
		for i, item := range val {
			s[i] = cloneDocumentValue(item)
		}
		return s
	case []byte:
		// Media payloads are shared as immutable values to avoid copying large
		// buffers at the request boundary.
		return val
	default:
		return cloneJSONContainer(v)
	}
}

func cloneJSONContainer(v any) any {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return v
	}

	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String || rv.IsNil() {
			return v
		}

		clone := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			clone.SetMapIndex(iter.Key(), clonedReflectValue(iter.Value(), rv.Type().Elem()))
		}
		return clone.Interface()

	case reflect.Slice:
		if rv.IsNil() {
			return v
		}

		clone := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		for i := range rv.Len() {
			clone.Index(i).Set(clonedReflectValue(rv.Index(i), rv.Type().Elem()))
		}
		return clone.Interface()
	}

	return v
}

func clonedReflectValue(value reflect.Value, target reflect.Type) reflect.Value {
	clone := reflect.ValueOf(cloneDocumentValue(value.Interface()))
	if clone.IsValid() && clone.Type().AssignableTo(target) {
		return clone
	}
	return value
}

// ShallowClone creates a copy of the top-level map and the messages slice.
// Individual message maps are shared with the original. Use this when
// downstream code treats message maps as read-only or performs its own
// copy-on-write when mutation is needed.
func (d D) ShallowClone() D {
	clone := make(D, len(d))
	maps.Copy(clone, d)

	if msgs, ok := clone["messages"].([]D); ok {
		newMsgs := make([]D, len(msgs))
		copy(newMsgs, msgs)
		clone["messages"] = newMsgs
	}

	return clone
}

// logSafeKeys defines the allowlist of fields that are safe to log.
// Fields like "messages" and "input" are excluded for privacy.
var logSafeKeys = []string{
	"dimensions",
	"dry_allowed_length",
	"dry_base",
	"dry_multiplier",
	"frequency_penalty",
	"logprobs",
	"max_completion_tokens",
	"max_output_tokens",
	"max_tokens",
	"min_p",
	"model",
	"n",
	"parallel_tool_calls",
	"presence_penalty",
	"repeat_last_n",
	"repeat_penalty",
	"return_documents",
	"seed",
	"store",
	"stream",
	"temperature",
	"tool_choice",
	"top_k",
	"top_logprobs",
	"top_n",
	"top_p",
	"truncate",
	"truncate_direction",
	"truncation",
}

// String returns a string representation of the document containing only
// fields that are safe to log. This excludes sensitive fields like messages
// and input which may contain private user data.
func (d D) String() string {
	var b strings.Builder

	for i, key := range logSafeKeys {
		v, ok := d[key]
		if !ok {
			continue
		}

		if i > 0 {
			b.WriteString(" ")
		}

		fmt.Fprintf(&b, "%s[%v]:", key, v)
	}

	return b.String()
}

func (d D) Messages() string {
	var b strings.Builder
	b.WriteString("\n")

	messages, _ := d["messages"].([]D)
	for i, m := range messages {
		role, _ := m["role"].(string)
		fmt.Fprintf(&b, "Message[%d] Role: %s\n", i, role)

		switch role {
		case "assistant":
			fmt.Fprintf(&b, "Message[%d] Content: %s\n", i, formatLogContent(m["content"]))
			if reasoning, exists := m["reasoning_content"]; exists {
				fmt.Fprintf(&b, "Message[%d] ReasoningContent: %s\n", i, formatLogContent(reasoning))
			}
			toolCalls, _ := m["tool_calls"].([]D)
			fmt.Fprintf(&b, "Message[%d] ToolCalls len=%d\n", i, len(toolCalls))
			for j, tc := range toolCalls {
				fmt.Fprintf(&b, "  tc[%d]: %#v\n", j, tc)
			}

		case "tool":
			fmt.Fprintf(&b, "Message[%d] tool_call_id: %v\n", i, m["tool_call_id"])
			fmt.Fprintf(&b, "Message[%d] Content: %s\n", i, formatLogContent(m["content"]))

		default:
			fmt.Fprintf(&b, "Message[%d] Content: %s\n", i, formatLogContent(m["content"]))
		}
	}

	return b.String()
}

// formatLogContent renders a message["content"] value for diagnostic logging
// without ever dumping raw media bytes. Text is intentionally not truncated
// because this output is only used when insecure logging is enabled. Binary
// content ([]byte, or []byte nested inside a normalized []any) is summarized
// as "BYTES (N bytes)".
func formatLogContent(content any) string {
	switch v := content.(type) {
	case nil:
		return "<nil>"
	case string:
		return v
	case []byte:
		return fmt.Sprintf("BYTES (%d bytes)", len(v))
	case []D:
		text := contentPartsText(v)
		return fmt.Sprintf("(%d parts, full text): %s", len(v), text)
	case []any:
		// Normalized multipart content (string and []byte parts). Never
		// %v-format the slice directly, so a single image []byte cannot
		// dump the entire decoded byte sequence.
		var text strings.Builder
		var byteBytes int
		var byteParts int
		for _, p := range v {
			switch pv := p.(type) {
			case string:
				text.WriteString(pv)
			case []byte:
				byteParts++
				byteBytes += len(pv)
			}
		}
		return fmt.Sprintf("(%d parts, %d media bytes in %d media parts, full text): %s",
			len(v), byteBytes, byteParts, text.String())
	default:
		return fmt.Sprintf("%v", v)
	}
}

// textMessageContent flattens OpenAI parts, leaving already normalized
// strings and byte slices alone. Keep the canonical part list if it has
// no text, as for a media-only turn on a text model.
func textMessageContent(value any) (any, bool) {
	switch value.(type) {
	case []D, []map[string]any, []any:
		parts, err := coerceMessageSlice(value)
		if err != nil {
			return nil, false
		}
		if text := contentPartsText(parts); text != "" {
			return text, true
		}
		_, typed := value.([]D)
		return parts, !typed
	default:
		return nil, false
	}
}

// contentPartsText extracts and concatenates text from OpenAI-style content
// part arrays ([{"type":"text","text":"..."},...]).
func contentPartsText(parts []D) string {
	var b strings.Builder
	for _, part := range parts {
		if t, _ := part["type"].(string); t == "text" {
			if text, _ := part["text"].(string); text != "" {
				b.WriteString(text)
			}
		}
	}
	return b.String()
}

// TextMessage create a new text message.
func TextMessage(role string, content string) D {
	return D{
		"role":    role,
		"content": content,
	}
}

// TextMessageArray creates a new text message using the OpenAI array format
// where content is [{"type": "text", "text": "..."}].
func TextMessageArray(role string, content string) D {
	return D{
		"role": role,
		"content": []D{
			{"type": "text", "text": content},
		},
	}
}

// ImageMessage create a new media message.
//
// The image part is emitted before the text part inside the user turn. Many
// multi-modal chat templates (e.g. Qwen2-Audio, Qwen-VL) were trained with
// the media token preceding the user's question, and putting text first can
// cause the model to ignore the media or produce nonsense output.
func ImageMessage(text string, media []byte, typ string) []D {
	encoded := base64.StdEncoding.EncodeToString(media)
	url := fmt.Sprintf("data:image/%s;base64,%s", typ, encoded)

	return []D{
		{
			"role": "user",
			"content": []D{
				{
					"type": "image_url",
					"image_url": D{
						"url": url,
					},
				},
				{
					"type": "text",
					"text": text,
				},
			},
		},
	}
}

// AudioMessage create a new media message.
//
// The audio part is emitted before the text part inside a single user turn,
// matching the shape llama-mtmd-cli builds for "-p <text> --audio <file>".
// Audio LLMs whose text side uses a standard Instruct chat template (e.g.
// Ultravox on Llama-3.x-Instruct) refuse to acknowledge the media when the
// audio and text live in separate user turns, because the template renders
// back-to-back user headers that the base model was never trained on. The
// single-turn shape is also the layout ImageMessage and VideoMessage use.
func AudioMessage(text string, media []byte, typ string) []D {
	encoded := base64.StdEncoding.EncodeToString(media)
	data := fmt.Sprintf("data:audio/%s;base64,%s", typ, encoded)

	return []D{
		{
			"role": "user",
			"content": []D{
				{
					"type": "input_audio",
					"input_audio": D{
						"data": data,
					},
				},
				{
					"type": "text",
					"text": text,
				},
			},
		},
	}
}

// VideoMessage create a new media message.
//
// The video part is emitted before the text part inside the user turn. Many
// multi-modal chat templates (e.g. Qwen2-Audio, Qwen-VL) were trained with
// the media token preceding the user's question, and putting text first can
// cause the model to ignore the media or produce nonsense output.
func VideoMessage(text string, media []byte, typ string) []D {
	encoded := base64.StdEncoding.EncodeToString(media)
	url := fmt.Sprintf("data:video/%s;base64,%s", typ, encoded)

	return []D{
		{
			"role": "user",
			"content": []D{
				{
					"type": "video_url",
					"video_url": D{
						"url": url,
					},
				},
				{
					"type": "text",
					"text": text,
				},
			},
		},
	}
}

// DocumentArray creates a new document array and can apply the
// set of documents.
func DocumentArray(doc ...D) []D {
	msgs := make([]D, len(doc))
	copy(msgs, doc)
	return msgs
}

// Messages combines individual messages (D) and message groups ([]D) into
// a single []D suitable for use as the "messages" field on a request. This
// lets you mix helpers like TextMessage (returns D) with helpers like
// ImageMessage or AudioMessage (return []D) in a single call.
//
// Unsupported item types panic, which signals a programmer error at the
// call site.
func Messages(items ...any) []D {
	msgs := make([]D, 0, len(items))

	for _, item := range items {
		switch v := item.(type) {
		case D:
			msgs = append(msgs, v)
		case []D:
			msgs = append(msgs, v...)
		default:
			panic(fmt.Sprintf("model.Messages: unsupported type %T", item))
		}
	}

	return msgs
}

// MapToModelD converts a map[string]any to a D.
func MapToModelD(m map[string]any) D {
	d := make(D, len(m))

	for k, v := range m {
		d[k] = convertValue(v)
	}

	return d
}

func convertValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return MapToModelD(val)

	case []any:
		allMaps := true
		for _, elem := range val {
			if _, ok := elem.(map[string]any); !ok {
				allMaps = false
				break
			}
		}

		if allMaps {
			result := make([]D, len(val))
			for i, elem := range val {
				result[i] = convertValue(elem).(D)
			}
			return result
		}

		// Mixed arrays can contain maps owned by the caller.
		result := make([]any, len(val))
		for i, elem := range val {
			result[i] = convertValue(elem)
		}

		return result

	default:
		return v
	}
}

// =============================================================================

type chatMessageURLData struct {
	// Only base64 encoded image is currently supported.
	URL string
}

type chatMessageRawData struct {
	// Only base64 encoded audio is currently supported.
	Data string
}

type chatMessageContent struct {
	Type      string
	Text      string
	ImageURL  chatMessageURLData
	VideoURL  chatMessageURLData
	AudioData chatMessageRawData
}

// chatMessage is the internal typed view of one user/assistant/tool message
// extracted from the raw request D. Content is one of:
//
//   - nil                          — no content (e.g. assistant tool_calls)
//   - string                       — plain text (or base64 string for Form1
//     when the SDK caller supplied bytes via plain string content)
//   - []byte                       — raw media bytes (Form1)
//   - []chatMessageContent         — typed multipart parts (Form2, OpenAI
//     image_url / video_url / input_audio)
type chatMessage struct {
	Role    string
	Content any
}

type chatMessages struct {
	Messages []chatMessage
}

// toChatMessages builds a typed chatMessages view of d["messages"] without
// going through a JSON marshal/unmarshal round-trip. It walks the D directly
// so:
//
//   - []byte content is preserved as []byte (no base64 round-trip just so
//     the caller can re-decode the same bytes a moment later in
//     detectMediaType);
//   - typed multipart parts ([]D / []any of maps with "type", "text",
//     "image_url", "video_url", "input_audio") are projected into
//     []chatMessageContent;
//   - text content is preserved as string.
//
// This is the single place where request shape is normalized for media
// detection. Other functions (detectMediaContent, toMediaMessage) consume
// chatMessages.Messages without re-parsing the underlying D.
func toChatMessages(d D) (chatMessages, error) {
	raw, ok := d["messages"]
	if !ok {
		return chatMessages{}, nil
	}

	msgs, err := coerceMessageSlice(raw)
	if err != nil {
		return chatMessages{}, err
	}

	out := chatMessages{Messages: make([]chatMessage, 0, len(msgs))}

	for i, msg := range msgs {
		var cm chatMessage
		if r, ok := msg["role"].(string); ok {
			cm.Role = r
		}

		c, hasContent := msg["content"]
		if !hasContent || c == nil {
			out.Messages = append(out.Messages, cm)
			continue
		}

		content, err := convertChatContent(c, i)
		if err != nil {
			return chatMessages{}, err
		}
		cm.Content = content

		out.Messages = append(out.Messages, cm)
	}

	return out, nil
}

// coerceMessageSlice accepts the common shapes that d["messages"] can hold
// after JSON decoding into a model.D: []D (the post-MapToModelD canonical
// shape), []any of map-likes (defensive — e.g. before validateDocument has
// tightened the shape), or []map[string]any.
func coerceMessageSlice(raw any) ([]D, error) {
	switch v := raw.(type) {
	case []D:
		return v, nil
	case []map[string]any:
		out := make([]D, len(v))
		for i, m := range v {
			out[i] = D(m)
		}
		return out, nil
	case []any:
		out := make([]D, 0, len(v))
		for i, item := range v {
			switch m := item.(type) {
			case D:
				out = append(out, m)
			case map[string]any:
				out = append(out, D(m))
			default:
				return nil, fmt.Errorf("messages[%d]: expected message map, got %T", i, item)
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("messages: expected []D, got %T", raw)
}

func convertChatContent(c any, msgIdx int) (any, error) {
	switch v := c.(type) {
	case string:
		return v, nil
	case []byte:
		return v, nil
	case []chatMessageContent:
		// Already in the target shape (e.g. test fixtures).
		return v, nil
	case []D:
		return chatMessagePartsFromMaps(v, msgIdx, dToMap)
	case []map[string]any:
		return chatMessagePartsFromMaps(v, msgIdx, identityMap)
	case []any:
		out := make([]chatMessageContent, 0, len(v))
		for j, p := range v {
			m, ok := mapFromPart(p)
			if !ok {
				return nil, fmt.Errorf("messages[%d].content[%d]: expected part map, got %T", msgIdx, j, p)
			}
			out = append(out, chatMessagePartFromMap(m))
		}
		return out, nil
	}
	return nil, fmt.Errorf("messages[%d].content: unsupported type %T", msgIdx, c)
}

func chatMessagePartsFromMaps[T any](parts []T, msgIdx int, toMap func(T) (map[string]any, bool)) ([]chatMessageContent, error) {
	out := make([]chatMessageContent, 0, len(parts))
	for j, p := range parts {
		m, ok := toMap(p)
		if !ok {
			return nil, fmt.Errorf("messages[%d].content[%d]: expected part map, got %T", msgIdx, j, p)
		}
		out = append(out, chatMessagePartFromMap(m))
	}
	return out, nil
}

func dToMap(d D) (map[string]any, bool)                   { return d, true }
func identityMap(m map[string]any) (map[string]any, bool) { return m, true }

func mapFromPart(p any) (map[string]any, bool) {
	switch v := p.(type) {
	case map[string]any:
		return v, true
	case D:
		return v, true
	}
	return nil, false
}

func chatMessagePartFromMap(m map[string]any) chatMessageContent {
	cm := chatMessageContent{}
	if t, ok := m["type"].(string); ok {
		cm.Type = t
	}
	if t, ok := m["text"].(string); ok {
		cm.Text = t
	}
	if u := urlDataFromAny(m["image_url"]); u != nil {
		cm.ImageURL = *u
	}
	if u := urlDataFromAny(m["video_url"]); u != nil {
		cm.VideoURL = *u
	}
	if a := rawDataFromAny(m["input_audio"]); a != nil {
		cm.AudioData = *a
	}
	return cm
}

func urlDataFromAny(v any) *chatMessageURLData {
	m, ok := mapFromPart(v)
	if !ok {
		return nil
	}
	if url, ok := m["url"].(string); ok {
		return &chatMessageURLData{URL: url}
	}
	return nil
}

func rawDataFromAny(v any) *chatMessageRawData {
	m, ok := mapFromPart(v)
	if !ok {
		return nil
	}
	if data, ok := m["data"].(string); ok {
		return &chatMessageRawData{Data: data}
	}
	return nil
}
