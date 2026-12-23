package kronk

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

type streamState struct {
	responseID      string
	createdAt       int64
	modelID         string
	d               model.D
	seq             int
	nextOutputIndex int
	msgOutputIndex  int
	msgID           string
	msgItemEmitted  bool
	fullText        strings.Builder
	fullReasoning   strings.Builder
	reasoningID     string
	reasoningIndex  int
	fcItems         []ResponseOutputItem
	fcIDs           []string
	fcOutputIndexes []int
	fcArgsAccum     []string
	toolCallsSeenID map[string]int
	terminal        model.ChatResponse
}

// responseStreamRequest snapshots only the fields echoed by the stream. The
// producer must not retain the caller's history or reread mutable request maps.
func responseStreamRequest(d model.D) model.D {
	echo := make(model.D)
	for _, key := range []string{
		"temperature", "top_p", "tool_choice", "truncation", "max_output_tokens",
		"max_tokens", "parallel_tool_calls", "store", "instructions", "user",
		"metadata", "reasoning", "reasoning_effort", "grammar", "json_schema",
		"response_format", "text", "tools",
	} {
		if value, ok := d[key]; ok {
			echo[key] = value
		}
	}
	return echo.Clone()
}

func (ss *streamState) errorEvent(err error) ResponseStreamEvent {
	event := ResponseStreamEvent{
		Type:           "error",
		SequenceNumber: ss.seq,
		Message:        err.Error(),
	}
	ss.seq++

	return event
}

func (ss *streamState) start() []ResponseStreamEvent {
	resp := ss.buildInProgressResponse()

	events := []ResponseStreamEvent{
		{
			Type:           "response.created",
			SequenceNumber: ss.seq,
			Response:       &resp,
		},
	}
	ss.seq++

	resp2 := ss.buildInProgressResponse()
	events = append(events, ResponseStreamEvent{
		Type:           "response.in_progress",
		SequenceNumber: ss.seq,
		Response:       &resp2,
	})
	ss.seq++

	return events
}

func (ss *streamState) process(chatResp model.ChatResponse) []ResponseStreamEvent {
	if len(chatResp.Choices) == 0 {
		if chatResp.Usage != nil {
			ss.terminal.Usage = chatResp.Usage
		}
		return nil
	}
	choice := chatResp.Choices[0]
	if choice.FinishReason() != "" {
		ss.terminal = chatResp
	}

	var events []ResponseStreamEvent

	// When FinishReason is set, the text/reasoning content is duplicated from
	// previous chunks, so skip processing it. However, tool calls may only
	// arrive with the final response, so we must still process those.
	if choice.FinishReasonPtr == nil && choice.Delta != nil {
		if delta := choice.Delta.Reasoning; delta != "" {
			events = append(events, ss.handleReasoningDelta(delta)...)
		}

		if delta := choice.Delta.Content; delta != "" {
			events = append(events, ss.handleTextDelta(delta)...)
		}
	}

	if choice.Message != nil && len(choice.Message.ToolCalls) > 0 {
		events = append(events, ss.handleToolCalls(choice.Message.ToolCalls)...)
	}

	return events
}

func (ss *streamState) complete() []ResponseStreamEvent {
	var events []ResponseStreamEvent
	if len(ss.terminal.Choices) == 0 {
		err := fmt.Errorf("responses: stream closed without a finish reason: %w", io.ErrUnexpectedEOF)
		failure := model.ChatResponseErr(ss.responseID, model.ObjectChatUnknown, ss.modelID, 0, err, model.Usage{})
		failure.Usage = ss.terminal.Usage
		ss.terminal = failure
	}

	finalResp := toChatResponseToResponses(ss.terminal, ss.d)
	finalResp.ID = ss.responseID
	finalResp.CreatedAt = ss.createdAt

	if ss.reasoningID != "" {
		events = append(events, ss.finalizeReasoningItem(finalResp.Status)...)
	}
	if ss.msgItemEmitted {
		events = append(events, ss.finalizeMessageItem(finalResp.Status)...)
	}
	events = append(events, ss.finalizeToolCalls(finalResp.Status)...)

	// Rebuild output items from streaming state so IDs and arguments
	// match what was already streamed to the client.
	output := make([]ResponseOutputItem, ss.nextOutputIndex)
	if ss.reasoningID != "" {
		output[ss.reasoningIndex] = ResponseOutputItem{
			Type: "reasoning", ID: ss.reasoningID, Status: finalResp.Status,
			Summary: []ResponseSummaryPart{{Type: "summary_text", Text: ss.fullReasoning.String()}},
		}
	}
	if ss.msgItemEmitted {
		output[ss.msgOutputIndex] = ResponseOutputItem{
			Type:   "message",
			ID:     ss.msgID,
			Status: finalResp.Status,
			Role:   model.RoleAssistant,
			Content: []ResponseContentItem{
				{Type: "output_text", Text: ss.fullText.String(), Annotations: []string{}},
			},
		}
	}
	for i, fcItem := range ss.fcItems {
		fcItem.Status = finalResp.Status
		a := ss.fcArgsAccum[i]
		fcItem.Arguments = &a
		output[ss.fcOutputIndexes[i]] = fcItem
	}
	finalResp.Output = output

	events = append(events, ResponseStreamEvent{
		Type:           "response." + finalResp.Status,
		SequenceNumber: ss.seq,
		Response:       &finalResp,
	})

	return events
}

func (ss *streamState) buildInProgressResponse() ResponseResponse {
	// Extract each event independently: consumers can edit a delivered event
	// while the stream is still publishing its siblings.
	params := extractInputParams(ss.d)
	return ResponseResponse{
		ID:               ss.responseID,
		Object:           "response",
		CreatedAt:        ss.createdAt,
		Status:           "in_progress",
		Model:            ss.modelID,
		Output:           []ResponseOutputItem{},
		Instructions:     params.Instructions,
		MaxOutputTokens:  params.MaxOutputTokens,
		ParallelToolCall: params.ParallelToolCalls,
		Reasoning:        params.Reasoning,
		Store:            params.Store,
		Temperature:      params.Temperature,
		Text:             params.Text,
		ToolChoice:       params.ToolChoice,
		Tools:            extractTools(ss.d),
		TopP:             params.TopP,
		Truncation:       params.Truncation,
		Usage:            ResponseUsage{},
		User:             params.User,
		Metadata:         params.Metadata,
	}
}

func (ss *streamState) handleReasoningDelta(delta string) []ResponseStreamEvent {
	var events []ResponseStreamEvent
	if ss.reasoningID == "" {
		ss.reasoningID = "rs_" + uuid.New().String()
		ss.reasoningIndex = ss.nextOutputIndex
		ss.nextOutputIndex++
		events = append(events, ResponseStreamEvent{
			Type: "response.output_item.added", SequenceNumber: ss.seq,
			OutputIndex: new(ss.reasoningIndex),
			Item: &ResponseOutputItem{
				Type: "reasoning", ID: ss.reasoningID, Status: "in_progress",
				Summary: []ResponseSummaryPart{{Type: "summary_text", Text: ""}},
			},
		})
		ss.seq++
		events = append(events, ResponseStreamEvent{
			Type: "response.reasoning_summary_part.added", SequenceNumber: ss.seq,
			ItemID: ss.reasoningID, OutputIndex: new(ss.reasoningIndex), SummaryIndex: new(0),
			Part: &ResponseContentItem{Type: "summary_text", Text: ""},
		})
		ss.seq++
	}
	ss.fullReasoning.WriteString(delta)
	events = append(events, ResponseStreamEvent{
		Type:           "response.reasoning_summary_text.delta",
		SequenceNumber: ss.seq,
		ItemID:         ss.reasoningID,
		OutputIndex:    new(ss.reasoningIndex),
		SummaryIndex:   new(0),
		Delta:          delta,
	})
	ss.seq++
	return events
}

func (ss *streamState) finalizeReasoningItem(status string) []ResponseStreamEvent {
	events := []ResponseStreamEvent{
		{
			Type: "response.reasoning_summary_text.done", SequenceNumber: ss.seq,
			ItemID: ss.reasoningID, OutputIndex: new(ss.reasoningIndex), SummaryIndex: new(0),
			Text: ss.fullReasoning.String(),
		},
		{
			Type: "response.reasoning_summary_part.done", SequenceNumber: ss.seq + 1,
			ItemID: ss.reasoningID, OutputIndex: new(ss.reasoningIndex), SummaryIndex: new(0),
			Part: &ResponseContentItem{Type: "summary_text", Text: ss.fullReasoning.String()},
		},
		{
			Type: "response.output_item.done", SequenceNumber: ss.seq + 2,
			OutputIndex: new(ss.reasoningIndex),
			Item: &ResponseOutputItem{
				Type: "reasoning", ID: ss.reasoningID, Status: status,
				Summary: []ResponseSummaryPart{{Type: "summary_text", Text: ss.fullReasoning.String()}},
			},
		},
	}
	ss.seq += len(events)
	return events
}

func (ss *streamState) handleTextDelta(delta string) []ResponseStreamEvent {
	var events []ResponseStreamEvent

	if !ss.msgItemEmitted {
		events = append(events, ss.emitMessageItemAdded()...)
	}

	ss.fullText.WriteString(delta)
	outputIndex := ss.msgOutputIndex
	contentIndex := 0
	events = append(events, ResponseStreamEvent{
		Type:           "response.output_text.delta",
		SequenceNumber: ss.seq,
		ItemID:         ss.msgID,
		OutputIndex:    &outputIndex,
		ContentIndex:   &contentIndex,
		Delta:          delta,
	})
	ss.seq++

	return events
}

func (ss *streamState) emitMessageItemAdded() []ResponseStreamEvent {
	ss.msgID = "msg_" + uuid.New().String()
	ss.msgItemEmitted = true
	ss.msgOutputIndex = ss.nextOutputIndex
	ss.nextOutputIndex++

	outputItem := ResponseOutputItem{
		Type:   "message",
		ID:     ss.msgID,
		Status: "in_progress",
		Role:   model.RoleAssistant,
		Content: []ResponseContentItem{
			{Type: "output_text", Text: "", Annotations: []string{}},
		},
	}
	outputIndex := ss.msgOutputIndex
	contentIndex := 0

	events := []ResponseStreamEvent{
		{
			Type:           "response.output_item.added",
			SequenceNumber: ss.seq,
			OutputIndex:    &outputIndex,
			Item:           &outputItem,
		},
	}
	ss.seq++

	contentPart := ResponseContentItem{Type: "output_text", Text: "", Annotations: []string{}}
	events = append(events, ResponseStreamEvent{
		Type:           "response.content_part.added",
		SequenceNumber: ss.seq,
		ItemID:         ss.msgID,
		OutputIndex:    new(outputIndex),
		ContentIndex:   &contentIndex,
		Part:           &contentPart,
	})
	ss.seq++

	return events
}

func (ss *streamState) handleToolCalls(toolCalls []model.ResponseToolCall) []ResponseStreamEvent {
	if ss.toolCallsSeenID == nil {
		ss.toolCallsSeenID = make(map[string]int)
	}

	var events []ResponseStreamEvent

	for _, tc := range toolCalls {
		idx, seen := ss.toolCallsSeenID[tc.ID]
		if !seen {
			idx = len(ss.fcItems)
			ss.toolCallsSeenID[tc.ID] = idx

			fcID := fmt.Sprintf("call_%s", uuid.New().String())
			ss.fcIDs = append(ss.fcIDs, fcID)
			ss.fcArgsAccum = append(ss.fcArgsAccum, "")
			ss.fcOutputIndexes = append(ss.fcOutputIndexes, ss.nextOutputIndex)
			ss.nextOutputIndex++

			emptyArgs := ""
			fcItem := ResponseOutputItem{
				Type:      "function_call",
				ID:        fcID,
				CallID:    tc.ID,
				Name:      tc.Function.Name,
				Status:    "in_progress",
				Arguments: &emptyArgs,
			}
			ss.fcItems = append(ss.fcItems, fcItem)

			outIdx := ss.fcOutputIndexes[idx]
			events = append(events, ResponseStreamEvent{
				Type:           "response.output_item.added",
				SequenceNumber: ss.seq,
				OutputIndex:    &outIdx,
				Item:           &fcItem,
			})
			ss.seq++
		}

		args, _ := json.Marshal(map[string]any(tc.Function.Arguments))
		argsDelta := string(args)

		ss.fcArgsAccum[idx] = argsDelta

		outIdx := ss.fcOutputIndexes[idx]
		events = append(events, ResponseStreamEvent{
			Type:           "response.function_call_arguments.delta",
			SequenceNumber: ss.seq,
			ItemID:         ss.fcIDs[idx],
			OutputIndex:    &outIdx,
			Delta:          argsDelta,
		})
		ss.seq++
	}

	return events
}

func (ss *streamState) finalizeMessageItem(status string) []ResponseStreamEvent {
	outputIndex := ss.msgOutputIndex
	contentIndex := 0
	events := []ResponseStreamEvent{
		{
			Type:           "response.output_text.done",
			SequenceNumber: ss.seq,
			ItemID:         ss.msgID,
			OutputIndex:    &outputIndex,
			ContentIndex:   &contentIndex,
			Text:           ss.fullText.String(),
		},
	}
	ss.seq++

	contentPart := ResponseContentItem{Type: "output_text", Text: ss.fullText.String(), Annotations: []string{}}
	events = append(events, ResponseStreamEvent{
		Type:           "response.content_part.done",
		SequenceNumber: ss.seq,
		ItemID:         ss.msgID,
		OutputIndex:    new(outputIndex),
		ContentIndex:   new(contentIndex),
		Part:           &contentPart,
	})
	ss.seq++

	outputItem := ResponseOutputItem{
		Type:   "message",
		ID:     ss.msgID,
		Status: status,
		Role:   model.RoleAssistant,
		Content: []ResponseContentItem{
			{Type: "output_text", Text: ss.fullText.String(), Annotations: []string{}},
		},
	}
	events = append(events, ResponseStreamEvent{
		Type:           "response.output_item.done",
		SequenceNumber: ss.seq,
		OutputIndex:    new(outputIndex),
		Item:           &outputItem,
	})
	ss.seq++

	return events
}

func (ss *streamState) finalizeToolCalls(status string) []ResponseStreamEvent {
	var events []ResponseStreamEvent

	for i, fcItem := range ss.fcItems {
		outIdx := ss.fcOutputIndexes[i]

		events = append(events, ResponseStreamEvent{
			Type:           "response.function_call_arguments.done",
			SequenceNumber: ss.seq,
			ItemID:         ss.fcIDs[i],
			OutputIndex:    &outIdx,
			Name:           fcItem.Name,
			Arguments:      ss.fcArgsAccum[i],
		})
		ss.seq++

		fcItem.Status = status
		a := ss.fcArgsAccum[i]
		fcItem.Arguments = &a
		events = append(events, ResponseStreamEvent{
			Type:           "response.output_item.done",
			SequenceNumber: ss.seq,
			OutputIndex:    new(outIdx),
			Item:           &fcItem,
		})
		ss.seq++
	}

	return events
}
