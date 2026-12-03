// El paquete diagnostic añade contexto seguro a fallos internos de casos de uso.
package diagnostic

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"terra/internal/platform/apperr"
	"terra/internal/platform/httpx"
)

// Wrap conserva la causa, registra la etapa interna y evita ruido para errores
// de negocio. Nunca incluye cuerpos de petición, credenciales ni tokens.
func Wrap(ctx context.Context, log *slog.Logger, operation, stage string, workerID uuid.UUID, err error) error {
	if err == nil {
		return nil
	}
	var appErr *apperr.Error
	if errors.As(err, &appErr) && appErr.Status < 500 {
		return err
	}
	if log != nil {
		attrs := []any{
			"request_id", httpx.RequestIDFrom(ctx),
			"operation", operation,
			"stage", stage,
			"worker_id", workerID.String(),
			"error", err,
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			attrs = append(attrs, "sqlstate", pgErr.Code)
		}
		log.Error("operation_failed", attrs...)
	}
	return fmt.Errorf("%s: %w", stage, err)
}
