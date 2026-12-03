//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"strings"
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

	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := repo.RecordTx(context.Background(), tx, audit.Event{
		Action: "integration.bad_metadata", TargetType: "test", Metadata: map[string]any{"bad": make(chan int)},
	}); err == nil {
		t.Fatal("RecordTx convirtió un error de serialización en un evento vacío")
	}
	var inserted int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events
		WHERE action='integration.bad_metadata'`).Scan(&inserted); err != nil {
		t.Fatal(err)
	}
	if inserted != 0 {
		t.Fatalf("evento inválido insertado: %d", inserted)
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
	createLegacyOrganizationHistory(t, pool)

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

	// Dos cambios rápidos del mismo trabajador deben conservar su identidad.
	rapidA := base.Add(10 * time.Minute)
	rapidAID := insertHistory(workerID, &areaB, &posB, &areaA, &posA,
		"Área Histórica B", "Cargo Histórico B", "Área Histórica A", "Cargo Histórico A",
		&adminID, rapidA)
	rapidBID := insertHistory(workerID, &areaA, &posA, &areaB, &posB,
		"Área Histórica A", "Cargo Histórico A", "Área Histórica B", "Cargo Histórico B",
		&adminID, rapidA.Add(time.Second))

	if _, err := pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'admin.user.updated','user',$2,$3,$4)`,
		adminID, workerID.String(), `{"kind":"worker","previous_status":"active","status":"active","area_id":"`+
			areaB.String()+`","position_id":"`+posB.String()+`","result":"applied"}`, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	matchedEventID := latestAuditID(t, pool, "admin.user.updated", workerID.String())
	for _, rapid := range []struct {
		area, position uuid.UUID
		at             time.Time
	}{
		{areaB, posB, rapidA.Add(time.Second)},
		{areaA, posA, rapidA.Add(2 * time.Second)},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO audit_events
			(actor_user_id, action, target_type, target_id, metadata_json, created_at)
			VALUES ($1,'admin.user.updated','user',$2,$3,$4)`,
			adminID, workerID.String(), `{"kind":"worker","previous_status":"active","status":"active","area_id":"`+
				rapid.area.String()+`","position_id":"`+rapid.position.String()+`","result":"applied"}`, rapid.at); err != nil {
			t.Fatal(err)
		}
	}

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
	if matched.Before.Status != "active" || matched.After.Status != "active" {
		t.Fatalf("fallback de estado histórico incorrecto: %+v", matched)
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

	rapidAEvent := historyMetadata(t, pool, rapidAID)
	rapidBEvent := historyMetadata(t, pool, rapidBID)
	if rapidAEvent.After.Area == nil || rapidAEvent.After.Area.Name != "Área Histórica B" ||
		rapidBEvent.After.Area == nil || rapidBEvent.After.Area.Name != "Área Histórica A" {
		t.Fatalf("cambios rápidos mal reconciliados: %+v %+v", rapidAEvent, rapidBEvent)
	}
	if rapidAEvent.LegacyID == rapidBEvent.LegacyID {
		t.Fatal("dos cambios rápidos compartieron el mismo evento")
	}

	var originals, linked int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT (metadata_json->>'legacy_organization_history_id'))
		FROM audit_events WHERE metadata_json->>'origin'='organization_history'`).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	originals = 5
	if linked != originals {
		t.Fatalf("registros históricos originales=%d enlazados=%d", originals, linked)
	}
}

func createLegacyOrganizationHistory(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `DROP TABLE IF EXISTS organization_history CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `CREATE TABLE organization_history (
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
}

func runHistoryMigration(t *testing.T, pool *pgxpool.Pool) error {
	t.Helper()
	body, err := migrations.FS.ReadFile("0013_worker_history_audit_unification.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(context.Background(), string(body))
	return err
}

func TestWorkerHistoryMigrationRejectsStatusOnlyEvent(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Estado A", "Cargo Estado A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Estado B", "Cargo Estado B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	adminID := seedAccount(t, pool, "Admin Estado", []string{"admin"}, nil, nil, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Estado B','Cargo Estado B','Área Estado A','Cargo Estado A')`,
		workerID, areaB, posB, areaA, posA, adminID, at); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'admin.user.updated','user',$2,$3,$4)`,
		adminID, workerID.String(), `{"kind":"worker","previous_status":"active","status":"suspended","area_id":"`+
			areaB.String()+`","position_id":"`+posB.String()+`","result":"applied"}`, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err == nil {
		t.Fatal("la migración asoció un evento exclusivo de estado")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
		WHERE table_name='organization_history')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("la tabla se retiró ante una correspondencia no demostrable")
	}
	var enriched int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events
		WHERE metadata_json->>'origin'='organization_history'`).Scan(&enriched); err != nil {
		t.Fatal(err)
	}
	if enriched != 0 {
		t.Fatalf("evento de estado enriquecido parcialmente: %d", enriched)
	}
}

func TestWorkerHistoryMigrationRejectsPersonalOnlyEvent(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Personal A", "Cargo Personal A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Personal B", "Cargo Personal B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Personal B','Cargo Personal B','Área Personal A','Cargo Personal A')`,
		workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4)`,
		workerID, workerID.String(), `{"kind":"worker","changed_fields":["first_name"],
			"before":{"status":"active","area":{"id":"`+areaA.String()+`","name":"Área Personal A"},
			          "position":{"id":"`+posA.String()+`","name":"Cargo Personal A"}},
			"after":{"status":"active","area":{"id":"`+areaB.String()+`","name":"Área Personal B"},
			         "position":{"id":"`+posB.String()+`","name":"Cargo Personal B"}},"result":"applied"}`, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err == nil {
		t.Fatal("la migración asoció un evento exclusivo de datos personales")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
		WHERE table_name='organization_history')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("la tabla se retiró ante una correspondencia personal")
	}
	var enriched int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events
		WHERE metadata_json->>'origin'='organization_history'`).Scan(&enriched); err != nil {
		t.Fatal(err)
	}
	if enriched != 0 {
		t.Fatalf("evento personal enriquecido parcialmente: %d", enriched)
	}
}

func TestWorkerHistoryMigrationPreservesPersonalChangedFields(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Mixta A", "Cargo Mixto A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Mixta B", "Cargo Mixto B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Mixta B','Cargo Mixto B','Área Mixta A','Cargo Mixto A')`,
		workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := pool.QueryRow(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4) RETURNING id`,
		workerID, workerID.String(), `{"kind":"worker","changed_fields":["first_name","last_name","area","position"],
			"before":{"status":"active","area":{"id":"`+areaA.String()+`","name":"Área Mixta A"},
			          "position":{"id":"`+posA.String()+`","name":"Cargo Mixto A"}},
			"after":{"status":"active","area":{"id":"`+areaB.String()+`","name":"Área Mixta B"},
			         "position":{"id":"`+posB.String()+`","name":"Cargo Mixto B"}},"result":"applied"}`, at.Add(time.Second)).Scan(&eventID); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err != nil {
		t.Fatalf("migración con indicadores personales: %v", err)
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT metadata_json FROM audit_events WHERE id=$1`, eventID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Changed []string       `json:"changed_fields"`
		Before  map[string]any `json:"before"`
		After   map[string]any `json:"after"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"first_name", "last_name", "area", "position"} {
		if !contains(metadata.Changed, field) {
			t.Fatalf("se perdió el indicador %s: %v", field, metadata.Changed)
		}
	}
	for _, snapshot := range []map[string]any{metadata.Before, metadata.After} {
		if _, ok := snapshot["first_name"]; ok {
			t.Fatalf("el snapshot expone nombres personales: %+v", snapshot)
		}
		if _, ok := snapshot["last_name"]; ok {
			t.Fatalf("el snapshot expone apellidos personales: %+v", snapshot)
		}
	}
}

func TestWorkerHistoryMigrationRejectsInconsistentSnapshots(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Snapshot A", "Cargo Snapshot A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Snapshot B", "Cargo Snapshot B")
	areaC, posC := helpers.SeedOrganization(t, pool, "Área Snapshot C", "Cargo Snapshot C")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Snapshot B','Cargo Snapshot B','Área Snapshot A','Cargo Snapshot A')`,
		workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4)`,
		workerID, workerID.String(), `{"kind":"worker","changed_fields":["area"],
			"before":{"status":"active","area":{"id":"`+areaC.String()+`","name":"Área Snapshot C"},
			          "position":{"id":"`+posC.String()+`","name":"Cargo Snapshot C"}},
			"after":{"status":"active","area":{"id":"`+areaB.String()+`","name":"Área Snapshot B"},
			         "position":{"id":"`+posB.String()+`","name":"Cargo Snapshot B"}},"result":"applied"}`, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err == nil {
		t.Fatal("la migración aceptó snapshots anteriores inconsistentes")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
		WHERE table_name='organization_history')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("la tabla se retiró pese a snapshots inconsistentes")
	}
}

func TestWorkerHistoryMigrationRejectsLegacyProfileWithoutChangedFields(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Legacy Perfil A", "Cargo Legacy Perfil A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Legacy Perfil B", "Cargo Legacy Perfil B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Legacy Perfil B','Cargo Legacy Perfil B','Área Legacy Perfil A','Cargo Legacy Perfil A')`,
		workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4)`,
		workerID, workerID.String(), `{"kind":"worker","area_id":"`+areaB.String()+
			`","position_id":"`+posB.String()+`","result":"applied"}`, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err == nil {
		t.Fatal("la migración asoció un perfil histórico sin evidencia organizativa")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
		WHERE table_name='organization_history')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("la tabla se retiró sin evidencia suficiente")
	}
	var enriched int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events
		WHERE metadata_json->>'origin'='organization_history'`).Scan(&enriched); err != nil {
		t.Fatal(err)
	}
	if enriched != 0 {
		t.Fatalf("evento legacy enriquecido parcialmente: %d", enriched)
	}
}

func TestWorkerHistoryMigrationRejectsIncompleteSnapshots(t *testing.T) {
	cases := []struct {
		name     string
		metadata string
	}{
		{
			name: "before sin area",
			metadata: `{"kind":"worker","changed_fields":["area"],
				"before":{"status":"active","position":{"id":"%POS_A%","name":"Cargo A"}},
				"after":{"status":"active","area":{"id":"%AREA_B%","name":"Área B"},
				         "position":{"id":"%POS_B%","name":"Cargo B"}},"result":"applied"}`,
		},
		{
			name: "after sin position",
			metadata: `{"kind":"worker","changed_fields":["position"],
				"before":{"status":"active","area":{"id":"%AREA_A%","name":"Área A"},
				          "position":{"id":"%POS_A%","name":"Cargo A"}},
				"after":{"status":"active","area":{"id":"%AREA_B%","name":"Área B"}},
				"position_id":"%POS_B%","result":"applied"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pool := helpers.Pool(t)
			ctx := context.Background()
			areaA, posA := helpers.SeedOrganization(t, pool, "Área Incompleta A", "Cargo Incompleto A")
			areaB, posB := helpers.SeedOrganization(t, pool, "Área Incompleta B", "Cargo Incompleto B")
			workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
			createLegacyOrganizationHistory(t, pool)
			at := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
			if _, err := pool.Exec(ctx, `INSERT INTO organization_history
				(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
				 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
				VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Incompleta B','Cargo Incompleto B','Área Incompleta A','Cargo Incompleto A')`,
				workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
				t.Fatal(err)
			}
			metadata := tc.metadata
			metadata = strings.ReplaceAll(metadata, "%AREA_A%", areaA.String())
			metadata = strings.ReplaceAll(metadata, "%POS_A%", posA.String())
			metadata = strings.ReplaceAll(metadata, "%AREA_B%", areaB.String())
			metadata = strings.ReplaceAll(metadata, "%POS_B%", posB.String())
			if _, err := pool.Exec(ctx, `INSERT INTO audit_events
				(actor_user_id, action, target_type, target_id, metadata_json, created_at)
				VALUES ($1,'user.profile.updated','user',$2,$3,$4)`,
				workerID, workerID.String(), metadata, at.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if err := runHistoryMigration(t, pool); err == nil {
				t.Fatal("la migración aceptó un snapshot incompleto")
			}
			var enriched int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events
				WHERE metadata_json->>'origin'='organization_history'`).Scan(&enriched); err != nil {
				t.Fatal(err)
			}
			if enriched != 0 {
				t.Fatalf("evento con snapshot incompleto enriquecido: %d", enriched)
			}
		})
	}
}

func TestWorkerHistoryMigrationAcceptsExplicitNullSnapshots(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Nula A", "Cargo Nulo A")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,NULL,NULL,$2,$3,$4,$5,'','','Área Nula A','Cargo Nulo A')`,
		workerID, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := pool.QueryRow(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4) RETURNING id`,
		workerID, workerID.String(), `{"kind":"worker","changed_fields":["area","position"],
			"before":{"status":"active","area":{"id":"`+areaA.String()+`","name":"Área Nula A"},
			          "position":{"id":"`+posA.String()+`","name":"Cargo Nulo A"}},
			"after":{"status":"active","area":null,"position":null},"result":"applied"}`, at.Add(time.Second)).Scan(&eventID); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err != nil {
		t.Fatalf("snapshots con nulos explícitos: %v", err)
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT metadata_json FROM audit_events WHERE id=$1`, eventID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Changed []string       `json:"changed_fields"`
		After   map[string]any `json:"after"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	if !contains(metadata.Changed, "area") || !contains(metadata.Changed, "position") {
		t.Fatalf("cambios organizativos perdidos: %v", metadata.Changed)
	}
	area, areaPresent := metadata.After["area"]
	position, positionPresent := metadata.After["position"]
	if !areaPresent || area != nil || !positionPresent || position != nil {
		t.Fatalf("los nulos explícitos no se conservaron: %+v", metadata.After)
	}
}

func TestWorkerHistoryMigrationRejectsEventMatchingMultipleRows(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Múltiple A", "Cargo Múltiple A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Múltiple B", "Cargo Múltiple B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	adminID := seedAccount(t, pool, "Admin Múltiple", []string{"admin"}, nil, nil, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	for offset := 0; offset < 2; offset++ {
		if _, err := pool.Exec(ctx, `INSERT INTO organization_history
			(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
			 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Múltiple B','Cargo Múltiple B','Área Múltiple A','Cargo Múltiple A')`,
			workerID, areaB, posB, areaA, posA, adminID, at.Add(time.Duration(offset)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'admin.user.updated','user',$2,$3,$4)`,
		adminID, workerID.String(), `{"kind":"worker","changed_fields":["area","position"],"area_id":"`+
			areaB.String()+`","position_id":"`+posB.String()+`","result":"applied"}`, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err == nil {
		t.Fatal("la migración aceptó un evento que coincide con varias filas")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
		WHERE table_name='organization_history')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("la tabla se retiró pese a la ambigüedad")
	}
	var enriched int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events
		WHERE metadata_json->>'origin'='organization_history'`).Scan(&enriched); err != nil {
		t.Fatal(err)
	}
	if enriched != 0 {
		t.Fatalf("evento enriquecido parcialmente: %d", enriched)
	}
}

func TestWorkerHistoryMigrationPreservesProfileStatusSnapshots(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Activación A", "Cargo Activación A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Activación B", "Cargo Activación B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "pending_profile")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Activación B','Cargo Activación B','Área Activación A','Cargo Activación A')`,
		workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := pool.QueryRow(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4) RETURNING id`,
		workerID, workerID.String(), `{"kind":"worker","changed_fields":["status","area","position"],
			"before":{"status":"pending_profile","area":{"id":"`+areaA.String()+`","name":"Área Activación A"},
			          "position":{"id":"`+posA.String()+`","name":"Cargo Activación A"}},
			"after":{"status":"active","area":{"id":"`+areaB.String()+`","name":"Área Activación B"},
			         "position":{"id":"`+posB.String()+`","name":"Cargo Activación B"}},"result":"applied"}`, at.Add(time.Second)).Scan(&eventID); err != nil {
		t.Fatal(err)
	}

	if err := runHistoryMigration(t, pool); err != nil {
		t.Fatalf("migración de activación: %v", err)
	}
	var beforeStatus, afterStatus, beforeArea, afterArea, beforePosition, afterPosition string
	var changed []string
	if err := pool.QueryRow(ctx, `SELECT metadata_json->'before'->>'status',
		metadata_json->'after'->>'status',
		metadata_json->'before'->'area'->>'id', metadata_json->'after'->'area'->>'id',
		metadata_json->'before'->'position'->>'id', metadata_json->'after'->'position'->>'id',
		ARRAY(SELECT jsonb_array_elements_text(metadata_json->'changed_fields'))
		FROM audit_events WHERE id=$1`, eventID).Scan(&beforeStatus, &afterStatus,
		&beforeArea, &afterArea, &beforePosition, &afterPosition, &changed); err != nil {
		t.Fatal(err)
	}
	if beforeStatus != "pending_profile" || afterStatus != "active" {
		t.Fatalf("transición de estado perdida: before=%q after=%q", beforeStatus, afterStatus)
	}
	if beforeArea != areaA.String() || afterArea != areaB.String() ||
		beforePosition != posA.String() || afterPosition != posB.String() {
		t.Fatalf("snapshots organizativos perdidos: %+v", []string{beforeArea, afterArea, beforePosition, afterPosition})
	}
	if !contains(changed, "status") {
		t.Fatalf("changed_fields.status perdido: %v", changed)
	}
	var names int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events
		WHERE id=$1 AND (metadata_json->'before' ? 'first_name' OR metadata_json->'before' ? 'last_name'
			OR metadata_json->'after' ? 'first_name' OR metadata_json->'after' ? 'last_name')`, eventID).Scan(&names); err != nil {
		t.Fatal(err)
	}
	if names != 0 {
		t.Fatal("se expusieron nombres personales en los snapshots")
	}
	if events := fCount(t, pool, `SELECT count(*) FROM audit_events
		WHERE action='user.profile.updated' AND target_id=$1 AND metadata_json->>'origin'='organization_history'`, workerID.String()); events != 1 {
		t.Fatalf("evento duplicado tras migrar: %d", events)
	}
}

func TestWorkerHistoryMigrationDoesNotInventStatusTransition(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Estable A", "Cargo Estable A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Estable B", "Cargo Estable B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Estable B','Cargo Estable B','Área Estable A','Cargo Estable A')`,
		workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := pool.QueryRow(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4) RETURNING id`,
		workerID, workerID.String(), `{"kind":"worker","changed_fields":["area"],
			"before":{"status":"active","area":{"id":"`+areaA.String()+`","name":"Área Estable A"},
			          "position":{"id":"`+posA.String()+`","name":"Cargo Estable A"}},
			"after":{"status":"active","area":{"id":"`+areaB.String()+`","name":"Área Estable B"},
			         "position":{"id":"`+posB.String()+`","name":"Cargo Estable B"}},"result":"applied"}`, at.Add(time.Second)).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	if err := runHistoryMigration(t, pool); err != nil {
		t.Fatalf("migración de estado estable: %v", err)
	}
	var beforeStatus, afterStatus string
	var changed []string
	if err := pool.QueryRow(ctx, `SELECT metadata_json->'before'->>'status', metadata_json->'after'->>'status',
		ARRAY(SELECT jsonb_array_elements_text(metadata_json->'changed_fields'))
		FROM audit_events WHERE id=$1`, eventID).Scan(&beforeStatus, &afterStatus, &changed); err != nil {
		t.Fatal(err)
	}
	if beforeStatus != "active" || afterStatus != "active" {
		t.Fatalf("estado estable alterado: before=%q after=%q", beforeStatus, afterStatus)
	}
	if contains(changed, "status") {
		t.Fatalf("transición de estado inventada: %v", changed)
	}
}

func TestWorkerHistoryMigrationPreservesExplicitNullStatus(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Nula Estado A", "Cargo Nula Estado A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Nula Estado B", "Cargo Nula Estado B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Nula Estado B','Cargo Nula Estado B','Área Nula Estado A','Cargo Nula Estado A')`,
		workerID, areaB, posB, areaA, posA, workerID, at); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := pool.QueryRow(ctx, `INSERT INTO audit_events
		(actor_user_id, action, target_type, target_id, metadata_json, created_at)
		VALUES ($1,'user.profile.updated','user',$2,$3,$4) RETURNING id`,
		workerID, workerID.String(), `{"kind":"worker","changed_fields":["status","area"],
			"before":{"status":null,"area":{"id":"`+areaA.String()+`","name":"Área Nula Estado A"},
			          "position":{"id":"`+posA.String()+`","name":"Cargo Nula Estado A"}},
			"after":{"status":"active","area":{"id":"`+areaB.String()+`","name":"Área Nula Estado B"},
			         "position":{"id":"`+posB.String()+`","name":"Cargo Nula Estado B"}},"result":"applied"}`, at.Add(time.Second)).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	if err := runHistoryMigration(t, pool); err != nil {
		t.Fatalf("migración con estado nulo explícito: %v", err)
	}
	var beforeHasStatus bool
	var beforeNull bool
	var afterStatus string
	if err := pool.QueryRow(ctx, `SELECT metadata_json->'before' ? 'status',
		metadata_json->'before'->'status' = 'null'::jsonb,
		metadata_json->'after'->>'status'
		FROM audit_events WHERE id=$1`, eventID).Scan(&beforeHasStatus, &beforeNull, &afterStatus); err != nil {
		t.Fatal(err)
	}
	if !beforeHasStatus || !beforeNull || afterStatus != "active" {
		t.Fatalf("estado nulo confundido con ausencia: has=%v null=%v after=%q", beforeHasStatus, beforeNull, afterStatus)
	}
}

func fCount(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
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

func TestWorkerHistoryMigrationFailsSafelyOnAmbiguity(t *testing.T) {
	pool := helpers.Pool(t)
	ctx := context.Background()
	areaA, posA := helpers.SeedOrganization(t, pool, "Área Ambigua A", "Cargo Ambiguo A")
	areaB, posB := helpers.SeedOrganization(t, pool, "Área Ambigua B", "Cargo Ambiguo B")
	workerID := helpers.SeedUser(t, pool, areaA, posA, "active")
	adminID := seedAccount(t, pool, "Admin Ambigüedad", []string{"admin"}, nil, nil, "active")
	createLegacyOrganizationHistory(t, pool)
	at := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO organization_history
		(user_id, area_id, position_id, previous_area_id, previous_position_id, actor_user_id, created_at,
		 area_name_snapshot, position_name_snapshot, previous_area_name_snapshot, previous_position_name_snapshot)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'Área Ambigua B','Cargo Ambiguo B','Área Ambigua A','Cargo Ambiguo A')`,
		workerID, areaB, posB, areaA, posA, adminID, at); err != nil {
		t.Fatal(err)
	}
	for offset := 1; offset <= 2; offset++ {
		if _, err := pool.Exec(ctx, `INSERT INTO audit_events
			(actor_user_id, action, target_type, target_id, metadata_json, created_at)
			VALUES ($1,'admin.user.updated','user',$2,$3,$4)`,
			adminID, workerID.String(), `{"kind":"worker","previous_status":"active","status":"active","area_id":"`+
				areaB.String()+`","position_id":"`+posB.String()+`","result":"applied"}`, at.Add(time.Duration(offset)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	if err := runHistoryMigration(t, pool); err == nil {
		t.Fatal("la migración aceptó una correspondencia ambigua")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
		WHERE table_name='organization_history')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("la tabla se retiró pese a la ambigüedad")
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events
		WHERE metadata_json->>'origin'='organization_history'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("se enriquecieron eventos ambiguos: %d", events)
	}
}
