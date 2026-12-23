package telemetry

import (
	"context"
	"log/slog"
	"maps"
	"slices"
)

// NewLogLabeler wraps h so that a record logged with a context that has labels
// (allLabels) carries them, each under its LogKey: gen_ai.conversation.id as
// gen_ai_conversation_id.
func NewLogLabeler(h slog.Handler) slog.Handler { return logLabeler{h} }

type logLabeler struct{ slog.Handler }

func (h logLabeler) Handle(ctx context.Context, r slog.Record) error {
	if labels := allLabels(ctx); len(labels) > 0 {
		r = r.Clone()
		for _, k := range slices.Sorted(maps.Keys(labels)) {
			r.AddAttrs(slog.String(LogKey(k), labels[k]))
		}
	}
	return h.Handler.Handle(ctx, r)
}

func (h logLabeler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logLabeler{h.Handler.WithAttrs(attrs)}
}

func (h logLabeler) WithGroup(name string) slog.Handler {
	return logLabeler{h.Handler.WithGroup(name)}
}
