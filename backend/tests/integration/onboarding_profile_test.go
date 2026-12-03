//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"terra/tests/helpers"
)

func profileBody(first, last string, area, position uuid.UUID) string {
	return fmt.Sprintf(`{"first_name":%q,"last_name":%q,"area_id":%q,"position_id":%q}`,
		first, last, area.String(), position.String())
}

func TestNewGoogleWorkerCanCompleteOnboarding(t *testing.T) {
	f := newAccountFixture(t)
	workerID := helpers.SeedPendingGoogleWorker(t, f.pool, "Ana Pérez", "ana.google@example.test")
	body := profileBody("Ana", "Pérez", f.areaID, f.positionID)

	rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), workerID,
		http.MethodPatch, "/api/v1/me/profile", body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("onboarding: status=%d body=%s", rec.Code, rec.Body.String())
	}

	var first, last, status string
	if err := f.pool.QueryRow(context.Background(), `SELECT first_name, last_name, status
		FROM users WHERE id=$1`, workerID).Scan(&first, &last, &status); err != nil {
		t.Fatal(err)
	}
	if first != "Ana" || last != "Pérez" || status != "active" {
		t.Fatalf("perfil no persistido: first=%q last=%q status=%q", first, last, status)
	}
	var areaID, positionID *uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `SELECT area_id, position_id FROM users WHERE id=$1`, workerID).
		Scan(&areaID, &positionID); err != nil {
		t.Fatal(err)
	}
	if areaID == nil || *areaID != f.areaID || positionID == nil || *positionID != f.positionID {
		t.Fatalf("asignación no persistida: area=%v cargo=%v", areaID, positionID)
	}
	if roles := f.count(t, `SELECT count(*) FROM user_roles ur JOIN system_roles sr ON sr.id=ur.role_id
		WHERE ur.user_id=$1 AND sr.key='user'`, workerID); roles != 1 {
		t.Fatalf("rol de trabajador alterado: %d", roles)
	}
	if identities := f.count(t, `SELECT count(*) FROM auth_identities WHERE user_id=$1 AND provider='google'`, workerID); identities != 1 {
		t.Fatalf("identidad Google alterada: %d", identities)
	}
	if events := f.count(t, `SELECT count(*) FROM audit_events
		WHERE action='user.profile.updated' AND target_id=$1`, workerID.String()); events != 1 {
		t.Fatalf("eventos de onboarding=%d", events)
	}

	eventID := latestEventID(t, f.pool, "user.profile.updated", workerID)
	metadata := eventMetadata(t, f.pool, eventID)
	if metadata.Kind != "worker" || metadata.Result != "applied" {
		t.Fatalf("metadatos del onboarding: %+v", metadata)
	}
	if metadata.Before["status"] != "pending_profile" || metadata.After["status"] != "active" {
		t.Fatalf("transición de activación: %+v", metadata)
	}
	if areaName(metadata.Before) != "" || areaName(metadata.After) != "Área Uno" {
		t.Fatalf("snapshots organizativos: %+v", metadata)
	}
	var actor uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `SELECT actor_user_id FROM audit_events WHERE id=$1`, eventID).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor != workerID {
		t.Fatalf("actor incorrecto: %s", actor)
	}
}

func TestWorkerWithNamesCanCompleteOrganization(t *testing.T) {
	f := newAccountFixture(t)
	workerID := helpers.SeedPendingGoogleWorker(t, f.pool, "Cuenta Pendiente", "pendiente@example.test")
	if _, err := f.pool.Exec(context.Background(), `UPDATE users SET first_name='Luisa', last_name='Ramos'
		WHERE id=$1`, workerID); err != nil {
		t.Fatal(err)
	}
	rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), workerID,
		http.MethodPatch, "/api/v1/me/profile", profileBody("Luisa", "Ramos", f.areaID, f.positionID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("perfil con nombres sin área: %d %s", rec.Code, rec.Body.String())
	}
	metadata := eventMetadata(t, f.pool, latestEventID(t, f.pool, "user.profile.updated", workerID))
	if metadata.Before["status"] != "pending_profile" || metadata.After["status"] != "active" {
		t.Fatalf("activación sin nombres nuevos: %+v", metadata)
	}
}

func TestOnboardingRejectsInvalidOrganization(t *testing.T) {
	f := newAccountFixture(t)
	workerID := helpers.SeedPendingGoogleWorker(t, f.pool, "Pendiente Inválido", "invalid@example.test")
	if _, err := f.pool.Exec(context.Background(), `UPDATE areas SET status='inactive' WHERE id=$1`, f.area2ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE positions SET status='inactive' WHERE id=$1`, f.position2ID); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		body string
	}{
		{"cargo de otra área", profileBody("Ana", "Pérez", f.areaID, f.position2ID)},
		{"área inactiva", profileBody("Ana", "Pérez", f.area2ID, f.position2ID)},
		{"área inexistente", profileBody("Ana", "Pérez", uuid.New(), f.positionID)},
		{"cargo inexistente", profileBody("Ana", "Pérez", f.areaID, uuid.New())},
	}
	for _, tc := range cases {
		rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), workerID,
			http.MethodPatch, "/api/v1/me/profile", tc.body, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status=%d body=%s", tc.name, rec.Code, rec.Body.String())
		}
	}
	if status := f.workerStatus(t, workerID); status != "pending_profile" {
		t.Fatalf("la cuenta pendiente cambió de estado: %s", status)
	}
	if events := f.count(t, `SELECT count(*) FROM audit_events WHERE target_id=$1`, workerID.String()); events != 0 {
		t.Fatalf("eventos tras validaciones fallidas: %d", events)
	}

	if _, err := f.pool.Exec(context.Background(), `UPDATE positions SET status='inactive' WHERE id=$1`, f.positionID); err != nil {
		t.Fatal(err)
	}
	rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), workerID,
		http.MethodPatch, "/api/v1/me/profile", profileBody("Ana", "Pérez", f.areaID, f.positionID), nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("cargo inactivo: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOnboardingNoOpAndAuditRollback(t *testing.T) {
	f := newAccountFixture(t)
	workerID := helpers.SeedPendingGoogleWorker(t, f.pool, "Sin Cambios", "noop@example.test")
	body := profileBody("Sin", "Cambios", f.areaID, f.positionID)
	for attempt := 0; attempt < 2; attempt++ {
		rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), workerID,
			http.MethodPatch, "/api/v1/me/profile", body, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("envío %d: %d %s", attempt, rec.Code, rec.Body.String())
		}
	}
	if events := f.count(t, `SELECT count(*) FROM audit_events
		WHERE action='user.profile.updated' AND target_id=$1`, workerID.String()); events != 1 {
		t.Fatalf("evento duplicado o ausente: %d", events)
	}

	pendingID := helpers.SeedPendingGoogleWorker(t, f.pool, "Rollback", "rollback@example.test")
	if _, err := f.pool.Exec(context.Background(), `CREATE OR REPLACE FUNCTION reject_profile_audit() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN
			IF NEW.action = 'user.profile.updated' THEN
				RAISE EXCEPTION 'auditoría rechazada';
			END IF;
			RETURN NEW;
		END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `CREATE TRIGGER reject_profile_audit_trigger BEFORE INSERT ON audit_events
		FOR EACH ROW EXECUTE FUNCTION reject_profile_audit()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS reject_profile_audit_trigger ON audit_events`)
		_, _ = f.pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS reject_profile_audit()`)
	})
	rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), pendingID,
		http.MethodPatch, "/api/v1/me/profile", profileBody("Roll", "Back", f.areaID, f.positionID), nil)
	if rec.Code == http.StatusOK {
		t.Fatal("onboarding exitoso sin auditoría")
	}
	if status := f.workerStatus(t, pendingID); status != "pending_profile" {
		t.Fatalf("activación parcial: %s", status)
	}
	var names string
	if err := f.pool.QueryRow(context.Background(), `SELECT COALESCE(first_name,'') FROM users WHERE id=$1`, pendingID).Scan(&names); err != nil {
		t.Fatal(err)
	}
	if names != "" {
		t.Fatalf("nombres persistidos sin auditoría: %q", names)
	}
}

func TestWorkerUpdateFailureRollsBack(t *testing.T) {
	f := newAccountFixture(t)
	workerID := helpers.SeedPendingGoogleWorker(t, f.pool, "Fallo Update", "update-fail@example.test")
	if _, err := f.pool.Exec(context.Background(), `CREATE OR REPLACE FUNCTION reject_worker_update() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'update rechazado'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), fmt.Sprintf(`CREATE TRIGGER reject_worker_update_trigger
		BEFORE UPDATE ON users FOR EACH ROW WHEN (OLD.id = '%s'::uuid)
		EXECUTE FUNCTION reject_worker_update()`, workerID)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS reject_worker_update_trigger ON users`)
		_, _ = f.pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS reject_worker_update()`)
	})
	rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), workerID,
		http.MethodPatch, "/api/v1/me/profile", profileBody("Fallo", "Update", f.areaID, f.positionID), nil)
	if rec.Code == http.StatusOK {
		t.Fatal("la actualización fallida se informó exitosa")
	}
	if events := f.count(t, `SELECT count(*) FROM audit_events WHERE target_id=$1`, workerID.String()); events != 0 {
		t.Fatalf("evento insertado tras fallo de actualización: %d", events)
	}
}

func TestAdminUpdatesPendingWorkerWithNullNames(t *testing.T) {
	f := newAccountFixture(t)
	workerID := helpers.SeedPendingGoogleWorker(t, f.pool, "Admin Pendiente", "admin-pending@example.test")
	body := fmt.Sprintf(`{"area_id":%q,"position_id":%q,"status":"active"}`,
		f.area2ID.String(), f.position2ID.String())
	rec := f.serve(t, http.HandlerFunc(f.adminHandler.UpdateUser), f.adminID,
		http.MethodPatch, "/api/v1/admin/users/"+workerID.String(), body,
		map[string]string{"id": workerID.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("actualización administrativa con nombres NULL: %d %s", rec.Code, rec.Body.String())
	}
	metadata := eventMetadata(t, f.pool, latestEventID(t, f.pool, "admin.user.updated", workerID))
	if areaName(metadata.Before) != "" || areaName(metadata.After) != "Área Dos" {
		t.Fatalf("snapshots administrativos: %+v", metadata)
	}
	var first *string
	if err := f.pool.QueryRow(context.Background(), `SELECT first_name FROM users WHERE id=$1`, workerID).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if first != nil {
		t.Fatalf("el administrador completó nombres personales: %v", *first)
	}
}

func TestConcurrentOnboardingKeepsSnapshotChain(t *testing.T) {
	f := newAccountFixture(t)
	workerID := helpers.SeedPendingGoogleWorker(t, f.pool, "Concurrente", "concurrent@example.test")
	bodies := []string{
		profileBody("Concurrente", "Uno", f.areaID, f.positionID),
		profileBody("Concurrente", "Dos", f.area2ID, f.position2ID),
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	codes := make([]int, len(bodies))
	for index, body := range bodies {
		wg.Add(1)
		go func(index int, body string) {
			defer wg.Done()
			<-start
			rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), workerID,
				http.MethodPatch, "/api/v1/me/profile", body, nil)
			codes[index] = rec.Code
		}(index, body)
	}
	close(start)
	wg.Wait()
	for _, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("onboarding concurrente: %d", code)
		}
	}
	rows, err := f.pool.Query(context.Background(), `SELECT metadata_json FROM audit_events
		WHERE action='user.profile.updated' AND target_id=$1 ORDER BY id`, workerID.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var snapshots []workerChangeMetadata
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var metadata workerChangeMetadata
		if err := json.Unmarshal(raw, &metadata); err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, metadata)
	}
	if len(snapshots) != 2 {
		t.Fatalf("eventos concurrentes=%d", len(snapshots))
	}
	if snapshots[0].After["status"] != snapshots[1].Before["status"] {
		t.Fatalf("cadena de estados incoherente: %+v", snapshots)
	}
	if areaName(snapshots[0].After) != areaName(snapshots[1].Before) {
		t.Fatalf("cadena organizativa incoherente: %+v", snapshots)
	}
}

func (f *accountFixture) workerStatus(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var status string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM users WHERE id=$1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}
