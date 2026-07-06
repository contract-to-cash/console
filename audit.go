package console

import (
	"context"
	"log/slog"

	"github.com/contract-to-cash/console/port"
)

// NewSlogAuditLog returns an AuditLog that writes one structured log record
// per console access. Suitable when your log pipeline is the audit store;
// implement port.AuditLog yourself to persist entries to a database instead.
func NewSlogAuditLog(logger *slog.Logger) port.AuditLog {
	if logger == nil {
		logger = slog.Default()
	}
	return &slogAuditLog{logger: logger}
}

type slogAuditLog struct {
	logger *slog.Logger
}

func (l *slogAuditLog) Record(ctx context.Context, e port.AuditEntry) error {
	l.logger.LogAttrs(ctx, slog.LevelInfo, "console.audit",
		slog.Time("time", e.Time),
		slog.String("outcome", string(e.Outcome)),
		slog.String("user_id", e.User.UserID),
		slog.String("user_email", e.User.Email),
		slog.String("method", e.Method),
		slog.String("action", e.Action),
		slog.String("resource_type", e.ResourceType),
		slog.String("resource_id", e.ResourceID),
		slog.String("query", e.Query),
		slog.String("remote_addr", e.RemoteAddr),
		slog.String("user_agent", e.UserAgent),
	)
	return nil
}
