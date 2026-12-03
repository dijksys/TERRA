package users

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"terra/internal/audit"
	"terra/internal/organization"
	"terra/internal/platform/apperr"
	"terra/internal/platform/diagnostic"
	"terra/internal/platform/validate"
)

type Service struct {
	repo  *Repository
	org   *organization.Repository
	audit *audit.Repository
	log   *slog.Logger
}

func NewService(repo *Repository, org *organization.Repository, auditRepo *audit.Repository) *Service {
	return &Service{repo: repo, org: org, audit: auditRepo, log: slog.Default()}
}

// SetLogger inyecta el logger estructurado de la API.
func (s *Service) SetLogger(log *slog.Logger) {
	if log != nil {
		s.log = log
	}
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*User, error) {
	return s.repo.GetByID(ctx, id)
}

// UpdateOwnProfile valida ambos campos y la relación área/cargo antes de escribir.
// La modificación y su evento de auditoría se confirman en la misma transacción.
func (s *Service) UpdateOwnProfile(ctx context.Context, userID uuid.UUID, in UpdateProfileInput, ipHash string) (*User, error) {
	const operation = "users.update_own_profile"
	in.FirstName = strings.TrimSpace(in.FirstName)
	in.LastName = strings.TrimSpace(in.LastName)
	fields := map[string]string{}
	validate.Required(fields, "first_name", in.FirstName)
	validate.Required(fields, "last_name", in.LastName)
	validate.MaxLen(fields, "first_name", in.FirstName, 100)
	validate.MaxLen(fields, "last_name", in.LastName, 100)
	if in.AreaID == nil {
		fields["area_id"] = "Seleccione un área."
	}
	if in.PositionID == nil {
		fields["position_id"] = "Seleccione un cargo."
	}
	if len(fields) > 0 {
		return nil, apperr.Invalid("Complete todos los campos obligatorios.", fields)
	}

	current, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !current.IsWorker() {
		return nil, apperr.Forbidden("Solo las cuentas de trabajador pueden actualizar su perfil organizativo.")
	}

	tx, err := s.repo.Begin(ctx)
	if err != nil {
		return nil, diagnostic.Wrap(ctx, s.log, operation, "transaction_begin", userID, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := s.repo.GetWorkerForUpdate(ctx, tx, userID)
	if err != nil {
		return nil, diagnostic.Wrap(ctx, s.log, operation, "worker_snapshot_before", userID, err)
	}
	area, err := s.org.GetAreaForUpdate(ctx, tx, *in.AreaID)
	if err != nil {
		return nil, s.invalidArea(ctx, err, userID)
	}
	if area.Status != "active" {
		return nil, apperr.Invalid("El área seleccionada está inactiva.",
			map[string]string{"area_id": "Seleccione un área activa."})
	}
	position, err := s.org.GetPositionForUpdate(ctx, tx, *in.PositionID)
	if err != nil {
		return nil, s.invalidPosition(ctx, err, userID)
	}
	if position.Status != "active" || position.AreaID != area.ID {
		return nil, apperr.Invalid("El cargo seleccionado no pertenece al área o está inactivo.",
			map[string]string{"position_id": "Seleccione un cargo activo del área elegida."})
	}
	if err := s.repo.UpdateProfileTx(ctx, tx, userID, in); err != nil {
		return nil, diagnostic.Wrap(ctx, s.log, operation, "worker_update", userID, err)
	}
	after, err := s.repo.GetWorkerForUpdate(ctx, tx, userID)
	if err != nil {
		return nil, diagnostic.Wrap(ctx, s.log, operation, "worker_snapshot_after", userID, err)
	}
	changed := ChangedFields(*before, *after)
	if len(changed) > 0 {
		if err := s.audit.RecordTx(ctx, tx, audit.Event{
			ActorUserID: &userID, Action: "user.profile.updated", TargetType: "user",
			TargetID: userID.String(), IPHash: ipHash,
			Metadata: map[string]any{
				"kind":           "worker",
				"changed_fields": changed,
				"before":         before.Metadata(),
				"after":          after.Metadata(),
				"result":         "applied",
			},
		}); err != nil {
			return nil, diagnostic.Wrap(ctx, s.log, operation, "audit_insert", userID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, diagnostic.Wrap(ctx, s.log, operation, "transaction_commit", userID, err)
	}
	updated, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return nil, diagnostic.Wrap(ctx, s.log, operation, "final_user_read", userID, err)
	}
	return updated, nil
}

func (s *Service) invalidArea(ctx context.Context, err error, userID uuid.UUID) error {
	var appErr *apperr.Error
	if errors.As(err, &appErr) && appErr.Status == 404 {
		return apperr.Invalid("El área seleccionada no existe.",
			map[string]string{"area_id": "Seleccione un área válida."})
	}
	return diagnostic.Wrap(ctx, s.log, "users.update_own_profile", "area_validation", userID, err)
}

func (s *Service) invalidPosition(ctx context.Context, err error, userID uuid.UUID) error {
	var appErr *apperr.Error
	if errors.As(err, &appErr) && appErr.Status == 404 {
		return apperr.Invalid("El cargo seleccionado no existe.",
			map[string]string{"position_id": "Seleccione un cargo válido."})
	}
	return diagnostic.Wrap(ctx, s.log, "users.update_own_profile", "position_validation", userID, err)
}
