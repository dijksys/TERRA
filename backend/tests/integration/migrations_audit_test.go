//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"terra/internal/audit"
	"terra/migrations"
	"terra/tests/helpers"
)

func TestMigrationsSeedAndAudit(t *testing.T) {
	pool := helpers.Pool(t)
	var roles int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM system_roles
		WHERE key IN ('admin','user','moderator','read_only')`).Scan(&roles); err != nil {
		t.Fatal(err)
	}
	if roles != 4 {
		t.Fatalf("roles de sistema esperados=4, obtenidos=%d", roles)
	}
	repo := audit.NewRepository(pool)
	if err := repo.RecordStrict(context.Background(), audit.Event{Action: "integration.test", TargetType: "test",
		TargetID: "abc", Metadata: map[string]any{"ok": true}}); err != nil {
		t.Fatal(err)
	}
	events, total, err := repo.List(context.Background(), audit.ListFilter{Page: 1, Size: 10})
	if err != nil || total != 1 || len(events) != 1 || events[0].Action != "integration.test" {
		t.Fatalf("auditoría: %v total=%d events=%v", err, total, events)
	}
}

type workerSnapshotMetadata struct {
	Status string `json:"status"`
	Area   *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"area"`
	Position *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"position"`
}

type workerHistoryMetadata struct {
	Kind         string                 `json:"kind"`
	Changed      []string               `json:"changed_fields"`
	Before       workerSnapshotMetadata `json:"before"`
	After        workerSnapshotMetadata `json:"after"`
	Origin       string                 `json:"origin"`
	LegacyID     int64                  `json:"legacy_organization_history_id"`
	PreviousStat string                 `json:"previous_status"`
	Status       string                 `json:"status"`
}

func historyMetadata(t *testing.T, pool *pgxpool.Pool, legacyID int64) workerHistoryMetadata {
	t.Helper()
	var raw []byte
	if err := pool.QueryRow(context.Background(), `SELECT metadata_json FROM audit_events
		WHERE (metadata_json->>'legacy_organization_history_id')::bigint = $1`, legacyID).Scan(&raw); err != nil {
		t.Fatalf("evento histórico %d: %v", legacyID, err)
	}
	var metadata workerHistoryMetadata
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatalf("metadata histórica: %v (%s)", err, raw)
	}
	return metadata
}

func TestWorkerHistoryMigrationReconcilesWithoutLoss(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Histórica A", "Cargo Histórico A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Histórica B", "Cargo Histórico B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	adminID := seedAccount(t, pool, "Admin Historia", []string{"admin"}, nil, nil, "active")

	// Recrear la tabla retirada para probar el traspaso sobre un esquema anterior.
	if _, err := pool.Exec(ctx, `CREATE TABLE organization_history (
		id bigserial PRIMARY KEY,
		user_id uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
		area_id uuid REFERENCES areas (id) ON DELETE RESTRICT,
		position_id uuid REFERENCES positions (id) ON DELETE RESTRICT,
		previous_area_id uuid REFERENCES areas (id) ON DELETE RESTRICT,
		previous_position_id uuid REFERENCES positions (id) ON DELETE RESTRICT,
		actor_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
		created_at timestamptz NOT NULL DEFAULT now(),
		area_name_snapshot text NOT NULL DEFAULT '',
		position_name_snapshot text NOT NULL DEFAULT '',
		previous_area_name_snapshot text NOT NULL DEFAULT '',
		previous_position_name_snapshot text NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	insertHistory := func(userID uuid.UUID, areaID, posID, prevArea, prevPos *uuid.UUID,
		areaName, posName, prevAreaName, prevPosName string, actor *uuid.UUID, at time.Time) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO organization_history
			(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
			 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
			userID, areaID, posID, prevArea, prevPos, actor, at,
			areaName, posName, prevAreaName, prevPosName).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	matchedID := insertHistory(workerID, &areaB, &posB, &areaA, &posA,
		"Área Histórica B", "Cargo Histórico B", "Área Histórica A", "Cargo Histórico A",
		&adminID, base)
	missingID := insertHistory(workerID, &areaA, &posA, &areaB, &posB,
		"Área Histórica A", "Cargo Histórico A", "Área Histórica B", "Cargo Histórico B",
		nil, base.Add(time.Minute))
	adminLegacyID := insertHistory(adminID, nil, nil, &areaA, &posA,
		"", "", "Área Histórica A", "Cargo Histórico A", nil, base.Add(2*time.Minute))

	if _, err := pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'admin.user.updated','user',$2,$3,$4)`,
		adminID, workerID.String(), `{"kind":"worker","previous_status":"active","status":"active","area_id":"`+
			areaB.String()+`","position_id":"`+posB.String()+`","result":"applied"}`, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	matchedEventID := latestAuditID(t, pool, "admin.user.updated", workerID.String())

	body, err := migrations.FS.ReadFile("0013_worker_history_audit_unification.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(body)); err != nil {
		t.Fatalf("migración 0013: %v", err)
	}

	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
		WHERE table_name='organization_history')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("organization_history no fue retirada")
	}

	matched := historyMetadata(t, pool, matchedID)
	if matched.Kind != "worker" || matched.Origin != "organization_history" {
		t.Fatalf("evento emparejado no enriquecido: %+v", matched)
	}
	if matched.Before.Area == nil || matched.Before.Area.ID != areaA.String() ||
		matched.After.Area == nil || matched.After.Area.ID != areaB.String() ||
		matched.Before.Position == nil || matched.After.Position == nil {
		t.Fatalf("snapshots del evento emparejado: %+v", matched)
	}
	if contains(matched.Changed, "status") {
		t.Fatalf("falso cambio de estado: %v", matched.Changed)
	}
	if matched.PreviousStat != "active" || matched.Status != "active" {
		t.Fatalf("estado original alterado: %+v", matched)
	}
	var matchedCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE id=$1`, matchedEventID).Scan(&matchedCount); err != nil {
		t.Fatal(err)
	}
	if matchedCount != 1 {
		t.Fatal("el evento emparejado se duplicó")
	}

	missing := historyMetadata(t, pool, missingID)
	if missing.Kind != "worker" || missing.Before.Area == nil ||
		missing.Before.Area.Name != "Área Histórica B" || missing.After.Area == nil ||
		missing.After.Area.Name != "Área Histórica A" {
		t.Fatalf("evento sin correspondencia: %+v", missing)
	}
	if missing.Before.Status != "" || missing.After.Status != "" {
		t.Fatalf("se inventó una transición de estado: %+v", missing)
	}

	adminLegacy := historyMetadata(t, pool, adminLegacyID)
	if adminLegacy.Kind != "administrative" || adminLegacy.After.Area != nil ||
		adminLegacy.Before.Area == nil || adminLegacy.Before.Area.Name != "Área Histórica A" {
		t.Fatalf("legado administrativo: %+v", adminLegacy)
	}

	var originals, linked int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT (metadata_json->>'legacy_organization_history_id'))
		FROM audit_events WHERE metadata_json->>'origin'='organization_history'`).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	originals = 3
	if linked != originals {
		t.Fatalf("registros históricos originales=%d enlazados=%d", originals, linked)
	}
}

func latestAuditID(t *testing.T, pool *pgxpool.Pool, action, target string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `SELECT id FROM audit_events
		WHERE action=$1 AND target_id=$2 ORDER BY id DESC LIMIT 1`, action, target).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
