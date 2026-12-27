// Package modeltext projects model messages for provider requests and summaries.
package modeltext

import (
	"strings"

	"github.com/CaliLuke/loom-mcp/v2/runtime/agent/model"
)

// WithoutThinking copies nonempty messages without thinking parts for token estimates.
func WithoutThinking(msgs []*model.Message) []*model.Message {
	out := make([]*model.Message, 0, len(msgs))
	for _, msg := range msgs {
		if msg == nil {
			continue
		}
		parts := make([]model.Part, 0, len(msg.Parts))
		for _, part := range msg.Parts {
			if _, ok := part.(model.ThinkingPart); ok {
				continue
			}
			parts = append(parts, part)
		}
		if len(parts) == 0 {
			continue
		}
		copied := *msg
		copied.Parts = parts
		out = append(out, &copied)
	}
	return out
}

// AssistantText concatenates provider output fragments without changing the wire text.
func AssistantText(content []model.Message) string {
	var text strings.Builder
	for _, message := range content {
		if message.Role != model.ConversationRoleAssistant {
			continue
		}
		for _, part := range message.Parts {
			switch actual := part.(type) {
			case model.TextPart:
				text.WriteString(actual.Text)
			case model.CitationsPart:
				text.WriteString(actual.Text)
			}
		}
	}
	return text.String()
}

// SummaryText joins assistant text and citation parts with line breaks for replay and evaluation.
func SummaryText(resp *model.Response) string {
	var text []string
	for _, message := range resp.Content {
		if message.Role != model.ConversationRoleAssistant {
			continue
		}
		for _, part := range message.Parts {
			switch p := part.(type) {
			case model.TextPart:
				text = append(text, p.Text)
			case *model.TextPart:
				if p != nil {
					text = append(text, p.Text)
				}
			case model.CitationsPart:
				text = append(text, p.Text)
			case *model.CitationsPart:
				if p != nil {
					text = append(text, p.Text)
				}
			}
		}
	}
	return strings.Join(text, "\n")
}
