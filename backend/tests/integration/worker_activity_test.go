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
	"github.com/jackc/pgx/v5/pgxpool"

	"terra/tests/helpers"
)

type workerChangeMetadata struct {
	Kind    string         `json:"kind"`
	Changed []string       `json:"changed_fields"`
	Before  map[string]any `json:"before"`
	After   map[string]any `json:"after"`
	Prev    string         `json:"previous_status"`
	Status  string         `json:"status"`
	Result  string         `json:"result"`
}

type workerActivityEvent struct {
	ID        int64                `json:"id"`
	ActorName string               `json:"actor_name"`
	Action    string               `json:"action"`
	TargetID  string               `json:"target_id"`
	Metadata  workerChangeMetadata `json:"metadata"`
}

func eventMetadata(t *testing.T, pool *pgxpool.Pool, id int64) workerChangeMetadata {
	t.Helper()
	var raw []byte
	if err := pool.QueryRow(context.Background(), `SELECT metadata_json FROM audit_events WHERE id=$1`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var metadata workerChangeMetadata
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatalf("metadata: %v (%s)", err, raw)
	}
	return metadata
}

func latestEventID(t *testing.T, pool *pgxpool.Pool, action string, target uuid.UUID) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `SELECT id FROM audit_events
		WHERE action=$1 AND target_id=$2 ORDER BY id DESC LIMIT 1`, action, target.String()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func areaName(snapshot map[string]any) string {
	area, _ := snapshot["area"].(map[string]any)
	name, _ := area["name"].(string)
	return name
}

func TestWorkerActivityUsesSingleAuditEvent(t *testing.T) {
	f := newAccountFixture(t)

	// Caso A: cambio exclusivo de estado.
	body := fmt.Sprintf(`{"area_id":%q,"position_id":%q,"status":"suspended"}`,
		f.areaID.String(), f.positionID.String())
	rec := f.serve(t, http.HandlerFunc(f.adminHandler.UpdateUser), f.adminID,
		http.MethodPatch, "/api/v1/admin/users/"+f.workerID.String(), body,
		map[string]string{"id": f.workerID.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("suspender: status=%d body=%s", rec.Code, rec.Body.String())
	}
	statusEvent := latestEventID(t, f.pool, "admin.user.updated", f.workerID)
	metadata := eventMetadata(t, f.pool, statusEvent)
	if metadata.Kind != "worker" || metadata.Result != "applied" {
		t.Fatalf("formato del evento: %+v", metadata)
	}
	assertStrings(t, "cambio de estado", metadata.Changed, []string{"status"})
	if metadata.Before["status"] != "active" || metadata.After["status"] != "suspended" {
		t.Fatalf("estado antes/después: %+v", metadata)
	}
	if _, ok := metadata.Before["area"]; !ok {
		t.Fatalf("snapshot de área ausente: %+v", metadata)
	}

	// El detalle y Auditoría leen el mismo evento persistido.
	detailRec := f.serve(t, http.HandlerFunc(f.adminHandler.User), f.adminID,
		http.MethodGet, "/api/v1/admin/users/"+f.workerID.String(), "",
		map[string]string{"id": f.workerID.String()})
	if detailRec.Code != http.StatusOK {
		t.Fatalf("detalle: %d %s", detailRec.Code, detailRec.Body.String())
	}
	var detail struct {
		Activity []workerActivityEvent `json:"activity"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Activity) != 1 || detail.Activity[0].ID != statusEvent {
		t.Fatalf("actividad del detalle: %+v", detail.Activity)
	}
	auditEvents, _, err := f.auditList(t, "admin.user.updated")
	if err != nil {
		t.Fatal(err)
	}
	if len(auditEvents) != 1 || auditEvents[0].ID != statusEvent {
		t.Fatalf("auditoría institucional: %+v", auditEvents)
	}

	// Caso B: cambio exclusivo de organización.
	body = fmt.Sprintf(`{"area_id":%q,"position_id":%q,"status":"suspended"}`,
		f.area2ID.String(), f.position2ID.String())
	rec = f.serve(t, http.HandlerFunc(f.adminHandler.UpdateUser), f.adminID,
		http.MethodPatch, "/api/v1/admin/users/"+f.workerID.String(), body,
		map[string]string{"id": f.workerID.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("reasignar: %d %s", rec.Code, rec.Body.String())
	}
	orgEvent := latestEventID(t, f.pool, "admin.user.updated", f.workerID)
	metadata = eventMetadata(t, f.pool, orgEvent)
	assertStrings(t, "cambio organizativo", metadata.Changed, []string{"area", "position"})
	if areaName(metadata.Before) != "Área Uno" || areaName(metadata.After) != "Área Dos" {
		t.Fatalf("nombres organizativos: %+v", metadata)
	}

	// Caso C: cambio combinado en un único evento.
	body = fmt.Sprintf(`{"area_id":%q,"position_id":%q,"status":"active"}`,
		f.areaID.String(), f.positionID.String())
	rec = f.serve(t, http.HandlerFunc(f.adminHandler.UpdateUser), f.adminID,
		http.MethodPatch, "/api/v1/admin/users/"+f.workerID.String(), body,
		map[string]string{"id": f.workerID.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("combinado: %d %s", rec.Code, rec.Body.String())
	}
	combinedID := latestEventID(t, f.pool, "admin.user.updated", f.workerID)
	metadata = eventMetadata(t, f.pool, combinedID)
	assertStrings(t, "cambio combinado", metadata.Changed, []string{"status", "area", "position"})
	if areaName(metadata.Before) != "Área Dos" || areaName(metadata.After) != "Área Uno" {
		t.Fatalf("snapshot combinado: %+v", metadata)
	}
}

func TestWorkerProfileActivityAndNoFalseChanges(t *testing.T) {
	f := newAccountFixture(t)

	// Caso D: el propio trabajador actualiza su perfil.
	body := fmt.Sprintf(`{"first_name":"Test","last_name":"User","area_id":%q,"position_id":%q}`,
		f.area2ID.String(), f.position2ID.String())
	rec := f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), f.workerID,
		http.MethodPatch, "/api/v1/me/profile", body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("perfil: %d %s", rec.Code, rec.Body.String())
	}
	profileID := latestEventID(t, f.pool, "user.profile.updated", f.workerID)
	metadata := eventMetadata(t, f.pool, profileID)
	assertStrings(t, "perfil propio", metadata.Changed, []string{"area", "position"})
	var actor uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `SELECT actor_user_id FROM audit_events WHERE id=$1`, profileID).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor != f.workerID {
		t.Fatalf("actor incorrecto: %s", actor)
	}

	// Caso F: una solicitud idéntica no crea un evento ficticio.
	before := f.count(t, `SELECT count(*) FROM audit_events WHERE action='user.profile.updated' AND target_id=$1`, f.workerID.String())
	rec = f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), f.workerID,
		http.MethodPatch, "/api/v1/me/profile", body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("perfil idéntico: %d %s", rec.Code, rec.Body.String())
	}
	after := f.count(t, `SELECT count(*) FROM audit_events WHERE action='user.profile.updated' AND target_id=$1`, f.workerID.String())
	if after != before {
		t.Fatalf("evento ficticio: antes=%d después=%d", before, after)
	}

	// Caso E: pending_profile -> active queda registrado.
	pendingID := helpers.SeedUser(t, f.pool, f.areaID, f.positionID, "pending_profile")
	rec = f.serve(t, http.HandlerFunc(f.userHandler.UpdateProfile), pendingID,
		http.MethodPatch, "/api/v1/me/profile", body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("activación: %d %s", rec.Code, rec.Body.String())
	}
	activation := eventMetadata(t, f.pool, latestEventID(t, f.pool, "user.profile.updated", pendingID))
	if !contains(activation.Changed, "status") || activation.Before["status"] != "pending_profile" ||
		activation.After["status"] != "active" {
		t.Fatalf("activación no registrada: %+v", activation)
	}
}

func TestWorkerActivityIsScopedToTarget(t *testing.T) {
	f := newAccountFixture(t)
	otherID := helpers.SeedUser(t, f.pool, f.areaID, f.positionID, "active")
	body := fmt.Sprintf(`{"area_id":%q,"position_id":%q,"status":"suspended"}`,
		f.area2ID.String(), f.position2ID.String())
	for _, id := range []uuid.UUID{f.workerID, otherID} {
		rec := f.serve(t, http.HandlerFunc(f.adminHandler.UpdateUser), f.adminID,
			http.MethodPatch, "/api/v1/admin/users/"+id.String(), body,
			map[string]string{"id": id.String()})
		if rec.Code != http.StatusOK {
			t.Fatalf("actualizar %s: %d %s", id, rec.Code, rec.Body.String())
		}
	}

	detailRec := f.serve(t, http.HandlerFunc(f.adminHandler.User), f.adminID,
		http.MethodGet, "/api/v1/admin/users/"+f.workerID.String(), "",
		map[string]string{"id": f.workerID.String()})
	var detail struct {
		Activity []workerActivityEvent `json:"activity"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Activity) != 1 || detail.Activity[0].TargetID != f.workerID.String() {
		t.Fatalf("actividad cruzada: %+v", detail.Activity)
	}
	for _, event := range detail.Activity {
		if event.TargetID != f.workerID.String() {
			t.Fatalf("evento de otro trabajador: %+v", event)
		}
		if event.Metadata.Before["area"] != nil {
			if area, ok := event.Metadata.Before["area"].(map[string]any); ok {
				if _, hasID := area["id"]; !hasID {
					t.Fatalf("snapshot sin identificador: %+v", area)
				}
				if _, hasName := area["name"]; !hasName {
					t.Fatalf("snapshot sin nombre: %+v", area)
				}
			}
		}
	}
}

func TestWorkerUpdateRollsBackWhenAuditFails(t *testing.T) {
	f := newAccountFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `CREATE OR REPLACE FUNCTION reject_worker_audit() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN
			IF NEW.action = 'admin.user.updated' THEN
				RAISE EXCEPTION 'auditoría rechazada';
			END IF;
			RETURN NEW;
		END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `CREATE TRIGGER reject_worker_audit_trigger BEFORE INSERT ON audit_events
		FOR EACH ROW EXECUTE FUNCTION reject_worker_audit()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS reject_worker_audit_trigger ON audit_events`)
		_, _ = f.pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS reject_worker_audit()`)
	})

	body := fmt.Sprintf(`{"area_id":%q,"position_id":%q,"status":"suspended"}`,
		f.area2ID.String(), f.position2ID.String())
	rec := f.serve(t, http.HandlerFunc(f.adminHandler.UpdateUser), f.adminID,
		http.MethodPatch, "/api/v1/admin/users/"+f.workerID.String(), body,
		map[string]string{"id": f.workerID.String()})
	if rec.Code == http.StatusOK {
		t.Fatal("la actualización se informó exitosa sin auditoría")
	}
	status, areaID := f.status(t, f.workerID)
	if status != "active" || areaID == nil || *areaID != f.areaID {
		t.Fatalf("cambio parcial persistido: status=%s area=%v", status, areaID)
	}
}

func TestWorkerConcurrentUpdatesKeepSnapshotChain(t *testing.T) {
	f := newAccountFixture(t)
	body := func(area, position uuid.UUID, status string) string {
		return fmt.Sprintf(`{"area_id":%q,"position_id":%q,"status":%q}`,
			area.String(), position.String(), status)
	}
	requests := []string{
		body(f.area2ID, f.position2ID, "active"),
		body(f.areaID, f.positionID, "suspended"),
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	codes := make([]int, len(requests))
	for index, payload := range requests {
		wg.Add(1)
		go func(index int, payload string) {
			defer wg.Done()
			<-start
			rec := f.serve(t, http.HandlerFunc(f.adminHandler.UpdateUser), f.adminID,
				http.MethodPatch, "/api/v1/admin/users/"+f.workerID.String(), payload,
				map[string]string{"id": f.workerID.String()})
			codes[index] = rec.Code
		}(index, payload)
	}
	close(start)
	wg.Wait()
	for _, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("actualización concurrente: %d", code)
		}
	}

	rows, err := f.pool.Query(context.Background(), `SELECT metadata_json FROM audit_events
		WHERE action='admin.user.updated' AND target_id=$1 ORDER BY id`, f.workerID.String())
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
	firstAfter := snapshots[0].After
	if firstAfter["status"] != snapshots[1].Before["status"] {
		t.Fatalf("cadena de estados incoherente: %+v %+v", snapshots[0], snapshots[1])
	}
	if areaName(snapshots[0].After) != areaName(snapshots[1].Before) {
		t.Fatalf("cadena organizativa incoherente: %+v %+v", snapshots[0], snapshots[1])
	}
}

func (f *accountFixture) auditList(t *testing.T, action string) ([]struct {
	ID int64 `json:"id"`
}, int, error) {
	t.Helper()
	rec := f.serve(t, http.HandlerFunc(f.adminHandler.AuditEvents), f.adminID,
		http.MethodGet, "/api/v1/admin/audit-events?action="+action+"&page_size=10", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("auditoría: %d %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
		Pagination struct {
			Total int `json:"total"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		return nil, 0, err
	}
	return response.Data, response.Pagination.Total, nil
}
