package kronk

import (
	"context"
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
	published       int
	nextOutputIndex int
	msgOutputIndex  int
	msgID           string
	msgItemEmitted  bool
	fullText        strings.Builder
	fullReasoning   strings.Builder
	reasoningID     string
	reasoningIndex  int
	fcItems         []ResponseOutputItem
	fcOutputIndexes []int
	terminal        ResponseResponse
	finishReason    string
	errorText       string
}

func (ss *streamState) stream(ctx context.Context, krn *Kronk, f streamingFunc[model.ChatResponse]) (<-chan ResponseStreamEvent, error) {
	var initial []ResponseStreamEvent
	start := func(m *model.Model) (<-chan model.ChatResponse, error) {
		// Snapshot only admitted requests, before model startup or caller reuse.
		initial = ss.start()
		return f(m)
	}
	return startStream(ctx, krn, start, ss.errorEvent, func(source <-chan model.ChatResponse, out chan<- ResponseStreamEvent) error {
		send := func(events []ResponseStreamEvent) error {
			for _, event := range events {
				if err := sendMessage(ctx, out, event); err != nil {
					return err
				}
				ss.published++
			}
			return nil
		}
		if err := send(initial); err != nil {
			return err
		}
		initial = nil
		for chunk := range source {
			if err := send(ss.process(chunk)); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return send(ss.complete())
	})
}

func (ss *streamState) errorEvent(err error) ResponseStreamEvent {
	// A batch may have been constructed but only partially delivered.
	return ResponseStreamEvent{Type: "error", SequenceNumber: ss.published, Message: err.Error()}
}

func (ss *streamState) start() []ResponseStreamEvent {
	resp := ss.buildInProgressResponse()
	resp2 := ss.buildInProgressResponse()
	ss.terminal = ss.buildInProgressResponse()
	ss.d = nil

	events := []ResponseStreamEvent{
		{Type: "response.created", SequenceNumber: ss.seq, Response: &resp},
		{Type: "response.in_progress", SequenceNumber: ss.seq + 1, Response: &resp2},
	}
	ss.seq += len(events)
	return events
}

func (ss *streamState) process(chatResp model.ChatResponse) []ResponseStreamEvent {
	if len(chatResp.Choices) == 0 {
		if chatResp.Usage != nil {
			ss.terminal.Usage = responseUsage(chatResp.Usage)
		}
		return nil
	}
	choice := chatResp.Choices[0]
	if reason := choice.FinishReason(); reason != "" {
		ss.finishReason = reason
		ss.terminal.Model = chatResp.Model
		ss.terminal.Usage = responseUsage(chatResp.Usage)
		if reason == model.FinishReasonError {
			ss.errorText = responseMessage(choice).Content
		}
	}

	var events []ResponseStreamEvent

	// When FinishReason is set, the text/reasoning content is duplicated from
	// previous chunks, so skip processing it. However, tool calls may only
	// arrive with the final response, so we must still process those.
	if choice.FinishReasonPtr == nil && choice.Delta != nil {
		if delta := choice.Delta.Reasoning; delta != "" {
			events = ss.handleReasoningDelta(delta)
		}

		if delta := choice.Delta.Content; delta != "" {
			events = ss.handleTextDelta(events, delta)
		}
	}

	if choice.Message != nil && len(choice.Message.ToolCalls) > 0 {
		events = append(events, ss.handleToolCalls(choice.Message.ToolCalls)...)
	}

	return events
}

func (ss *streamState) complete() []ResponseStreamEvent {
	var events []ResponseStreamEvent
	finalResp := ss.terminal
	if ss.finishReason == "" {
		err := fmt.Errorf("responses: stream closed without a finish reason: %w", io.ErrUnexpectedEOF)
		ss.finishReason = model.FinishReasonError
		ss.errorText = err.Error()
	}
	finalResp.finish(ss.finishReason, ss.errorText)

	if ss.reasoningID != "" {
		events = append(events, ss.finalizeReasoningItem(finalResp.Status)...)
	}
	if ss.msgItemEmitted {
		events = append(events, ss.finalizeMessageItem(finalResp.Status)...)
	}
	events = append(events, ss.finalizeToolCalls(finalResp.Status)...)

	// Use the published indexes, IDs and serialized arguments directly.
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
	resp := responseMetadata(ss.d)
	resp.ID = ss.responseID
	resp.CreatedAt = ss.createdAt
	resp.Status = "in_progress"
	resp.Model = ss.modelID
	resp.Output = []ResponseOutputItem{}
	return resp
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

func (ss *streamState) handleTextDelta(events []ResponseStreamEvent, delta string) []ResponseStreamEvent {
	if !ss.msgItemEmitted {
		events = ss.emitMessageItemAdded(events)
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

func (ss *streamState) emitMessageItemAdded(events []ResponseStreamEvent) []ResponseStreamEvent {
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

	events = append(events, ResponseStreamEvent{
		Type:           "response.output_item.added",
		SequenceNumber: ss.seq,
		OutputIndex:    &outputIndex,
		Item:           &outputItem,
	})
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
	var events []ResponseStreamEvent

	// Message.ToolCalls contains complete calls, not fragments keyed by ID.
	for _, tc := range toolCalls {
		item := responseFunctionCall(tc, "in_progress")
		outIdx := ss.nextOutputIndex
		ss.nextOutputIndex++
		ss.fcItems = append(ss.fcItems, item)
		ss.fcOutputIndexes = append(ss.fcOutputIndexes, outIdx)

		added := item
		added.Arguments = new("")
		events = append(events, ResponseStreamEvent{
			Type:           "response.output_item.added",
			SequenceNumber: ss.seq,
			OutputIndex:    new(outIdx),
			Item:           &added,
		})
		ss.seq++

		events = append(events, ResponseStreamEvent{
			Type:           "response.function_call_arguments.delta",
			SequenceNumber: ss.seq,
			ItemID:         item.ID,
			OutputIndex:    new(outIdx),
			Delta:          *item.Arguments,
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
			ItemID:         fcItem.ID,
			OutputIndex:    &outIdx,
			Name:           fcItem.Name,
			Arguments:      *fcItem.Arguments,
		})
		ss.seq++

		fcItem.Status = status
		fcItem.Arguments = new(*fcItem.Arguments)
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
