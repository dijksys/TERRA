//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"terra/internal/audit"
	"terra/internal/downloads"
	"terra/internal/organization"
	"terra/internal/reports"
	"terra/tests/helpers"
)

func newReportsHandler(t *testing.T, f *accountFixture) *reports.Handler {
	t.Helper()
	location, err := time.LoadLocation("America/Lima")
	if err != nil {
		t.Fatal(err)
	}
	svc := reports.NewService(reports.NewRepository(f.pool), organization.NewRepository(f.pool), audit.NewRepository(f.pool), location)
	return reports.NewHandler(svc, "ip-secret", location)
}

func seedReportData(t *testing.T, f *accountFixture) uuid.UUID {
	t.Helper()
	worker2 := helpers.SeedUser(t, f.pool, f.area2ID, f.position2ID, "active")
	helpers.SeedPolicy(t, f.pool, "2026-12")
	conn1 := helpers.SeedConnection(t, f.pool, f.workerID, "2026-12")
	helpers.SeedConnection(t, f.pool, worker2, "2026-12")
	if _, err := f.pool.Exec(context.Background(), `UPDATE drive_connections
		SET refresh_token_ciphertext = '\x01' WHERE user_id = ANY($1)`,
		[]uuid.UUID{f.workerID, worker2}); err != nil {
		t.Fatal(err)
	}
	repo := downloads.NewRepository(f.pool)
	_, _, err := repo.Create(context.Background(), &downloads.Job{
		ID: uuid.New(), RequestedByUserID: f.workerID, DriveOwnerUserID: f.workerID,
		DriveConnectionID: conn1, AreaID: f.areaID, PositionID: f.positionID,
		AreaName: "Área Uno", PositionName: "Cargo Uno", AreaSlug: "area-uno",
		PositionSlug: "cargo-uno", ScopeType: downloads.ScopeMyDriveFull,
		IdempotencyKey: "report-job",
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	auditRepo := audit.NewRepository(f.pool)
	auditRepo.Record(context.Background(), audit.Event{
		ActorUserID: &f.adminID, Action: "download_job.created", TargetType: "download_job",
		TargetID: "job-1", Metadata: map[string]any{"scope_type": "my_drive_full", "idempotency_key": "secreto"},
	})
	auditRepo.Record(context.Background(), audit.Event{
		ActorUserID: &f.adminID, Action: "admin.account.created", TargetType: "user",
		TargetID: "admin-2", Metadata: map[string]any{"role": "admin"},
	})
	return worker2
}

func reportCatalog(t *testing.T, h *reports.Handler, f *accountFixture, actor uuid.UUID) (int, map[string]any) {
	t.Helper()
	rec := f.serve(t, http.HandlerFunc(h.Catalog), actor, http.MethodGet, "/api/v1/admin/reports", "", nil)
	if rec.Code != http.StatusOK {
		return rec.Code, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("catálogo JSON: %v", err)
	}
	return rec.Code, payload
}

func TestReportsCatalogResolvesScopeFromPermissions(t *testing.T) {
	f := newAccountFixture(t)
	h := newReportsHandler(t, f)

	status, admin := reportCatalog(t, h, f, f.adminID)
	if status != http.StatusOK || len(admin["data"].([]any)) != 5 || len(admin["areas"].([]any)) == 0 {
		t.Fatalf("admin: status=%d payload=%v", status, admin)
	}
	status, moderator := reportCatalog(t, h, f, f.moderatorID)
	if status != http.StatusOK || len(moderator["data"].([]any)) != 4 {
		t.Fatalf("moderador: status=%d payload=%v", status, moderator)
	}
	for _, raw := range moderator["data"].([]any) {
		report := raw.(map[string]any)
		if report["id"] == reports.ReportOrganization {
			t.Fatal("el moderador recibió el resumen organizacional")
		}
		if report["scope"] != reports.ScopeOperational {
			t.Fatalf("alcance operacional esperado: %v", report)
		}
	}
	status, readOnly := reportCatalog(t, h, f, f.readOnlyID)
	if status != http.StatusOK || len(readOnly["data"].([]any)) != 5 {
		t.Fatalf("solo lectura: status=%d payload=%v", status, readOnly)
	}
	if status, _ := reportCatalog(t, h, f, f.workerID); status != http.StatusForbidden {
		t.Fatalf("trabajador: status=%d, se esperaba 403", status)
	}
}

func TestReportsPreviewFiltersAndOperationalSeparation(t *testing.T) {
	f := newAccountFixture(t)
	worker2 := seedReportData(t, f)
	h := newReportsHandler(t, f)

	preview := func(actor uuid.UUID, target string) (int, map[string]any) {
		rec := f.serve(t, http.HandlerFunc(h.Preview), actor, http.MethodGet, target, "", map[string]string{"report": strings.Split(strings.TrimPrefix(target, "/api/v1/admin/reports/"), "/")[0]})
		if rec.Code != http.StatusOK {
			return rec.Code, nil
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("preview JSON: %v", err)
		}
		return rec.Code, payload
	}

	status, workers := preview(f.adminID, "/api/v1/admin/reports/workers/preview?area_id="+f.areaID.String()+"&status=active")
	if status != http.StatusOK || workers["report"] != reports.ReportWorkers {
		t.Fatalf("trabajadores: status=%d payload=%v", status, workers)
	}
	if got := int(workers["pagination"].(map[string]any)["total"].(float64)); got != 1 {
		t.Fatalf("total filtrado por área=%d, se esperaba 1", got)
	}
	status, filtered := preview(f.adminID, "/api/v1/admin/reports/workers/preview?area_id="+f.area2ID.String())
	if status != http.StatusOK || int(filtered["pagination"].(map[string]any)["total"].(float64)) != 1 {
		t.Fatalf("área dos: status=%d payload=%v", status, filtered)
	}
	if status, _ := preview(f.adminID, "/api/v1/admin/reports/workers/preview?from=2099-01-01"); status != http.StatusOK {
		t.Fatalf("fecha futura: status=%d", status)
	}
	status, future := preview(f.adminID, "/api/v1/admin/reports/workers/preview?from=2099-01-01")
	if int(future["pagination"].(map[string]any)["total"].(float64)) != 0 {
		t.Fatal("el filtro de fecha no se aplicó")
	}

	if status, _ := preview(f.moderatorID, "/api/v1/admin/reports/organization/preview"); status != http.StatusForbidden {
		t.Fatalf("moderador organización: status=%d, se esperaba 403", status)
	}
	status, auditReport := preview(f.moderatorID, "/api/v1/admin/reports/audit/preview?scope=full")
	if status != http.StatusOK {
		t.Fatalf("moderador auditoría: status=%d", status)
	}
	raw, _ := json.Marshal(auditReport)
	if strings.Contains(string(raw), "admin.account.created") {
		t.Fatalf("el moderador recibió auditoría administrativa: %s", raw)
	}
	if strings.Contains(string(raw), "secreto") || strings.Contains(string(raw), "idempotency_key") {
		t.Fatalf("metadatos sensibles expuestos: %s", raw)
	}
	status, connections := preview(f.adminID, "/api/v1/admin/reports/drive_connections/preview")
	if status != http.StatusOK {
		t.Fatalf("conexiones: status=%d", status)
	}
	connectionJSON, _ := json.Marshal(connections)
	if strings.Contains(string(connectionJSON), "@example.test") || strings.Contains(string(connectionJSON), "refresh_token") {
		t.Fatalf("conexiones expusieron datos sensibles: %s", connectionJSON)
	}

	for _, target := range []string{
		"/api/v1/admin/reports/workers/preview?area_id=no-es-uuid",
		"/api/v1/admin/reports/downloads/preview?position_id=" + f.positionID.String(),
		"/api/v1/admin/reports/audit/preview?area_id=" + f.areaID.String(),
		"/api/v1/admin/reports/workers/preview?status=inventado",
		"/api/v1/admin/reports/nope/preview",
	} {
		code, _ := preview(f.adminID, target)
		if code != http.StatusBadRequest && code != http.StatusUnprocessableEntity && code != http.StatusNotFound {
			t.Fatalf("%s: status=%d", target, code)
		}
	}
	if status, _ := preview(f.workerID, "/api/v1/admin/reports/workers/preview"); status != http.StatusForbidden {
		t.Fatalf("trabajador preview: status=%d", status)
	}
	_ = worker2
}

func TestReportsExportsPDFXLSXAndAudit(t *testing.T) {
	f := newAccountFixture(t)
	seedReportData(t, f)
	h := newReportsHandler(t, f)
	export := func(actor uuid.UUID, report, query string) (int, http.Header, []byte) {
		rec := f.serve(t, http.HandlerFunc(h.Export), actor, http.MethodGet,
			"/api/v1/admin/reports/"+report+"/export?"+query, "", map[string]string{"report": report})
		return rec.Code, rec.Header(), rec.Body.Bytes()
	}

	status, headers, pdf := export(f.adminID, "workers", "format=pdf")
	if status != http.StatusOK || !strings.HasPrefix(string(pdf), "%PDF") || headers.Get("Content-Type") != "application/pdf" {
		t.Fatalf("PDF: status=%d type=%s bytes=%d", status, headers.Get("Content-Type"), len(pdf))
	}
	if !strings.Contains(headers.Get("Content-Disposition"), "attachment") || headers.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("cabeceras PDF: %v", headers)
	}
	status, headers, xlsx := export(f.adminID, "workers", "format=xlsx")
	if status != http.StatusOK || len(xlsx) < 4 || string(xlsx[:2]) != "PK" ||
		headers.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("XLSX: status=%d type=%s bytes=%d", status, headers.Get("Content-Type"), len(xlsx))
	}

	status, _, moderatorPDF := export(f.moderatorID, "audit", "format=pdf")
	if status != http.StatusOK || !strings.HasPrefix(string(moderatorPDF), "%PDF") {
		t.Fatalf("moderador auditoría PDF: status=%d", status)
	}
	if status, _, _ := export(f.moderatorID, "organization", "format=pdf"); status != http.StatusForbidden {
		t.Fatalf("moderador organización: status=%d", status)
	}
	if status, _, _ := export(f.workerID, "workers", "format=pdf"); status != http.StatusForbidden {
		t.Fatalf("trabajador export: status=%d", status)
	}
	if status, _, _ := export(f.adminID, "workers", "format=txt"); status != http.StatusBadRequest {
		t.Fatalf("formato inválido: status=%d", status)
	}

	var recorded int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events
		WHERE action='admin.report.exported' AND actor_user_id=$1`, f.adminID).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != 2 {
		t.Fatalf("exportaciones auditadas=%d, se esperaban 2", recorded)
	}

	auditRepo := audit.NewRepository(f.pool)
	operational, operationalTotal, err := auditRepo.List(context.Background(), audit.ListFilter{
		Action: "admin.report.exported", Scope: audit.ScopeOperational, Page: 1, Size: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if operationalTotal != 1 || len(operational) != 1 || operational[0].Metadata["scope"] != reports.ScopeOperational {
		t.Fatalf("auditoría operacional de exportaciones: total=%d data=%+v", operationalTotal, operational)
	}
	full, fullTotal, err := auditRepo.List(context.Background(), audit.ListFilter{
		Action: "admin.report.exported", Scope: audit.ScopeFull, Page: 1, Size: 100,
	})
	if err != nil || fullTotal != 3 || len(full) != 3 {
		t.Fatalf("auditoría completa de exportaciones: total=%d err=%v", fullTotal, err)
	}
	if _, leaked := full[0].Metadata["refresh_token"]; leaked {
		t.Fatal("la auditoría de exportación expuso credenciales")
	}
}

func TestReportsExportRequiresAuditPersistence(t *testing.T) {
	f := newAccountFixture(t)
	seedReportData(t, f)
	h := newReportsHandler(t, f)
	if err := audit.NewRepository(f.pool).RecordStrict(context.Background(), audit.Event{
		Action: "admin.report.exported", TargetType: "report",
		Metadata: map[string]any{"invalid": make(chan int)},
	}); err == nil {
		t.Fatal("RecordStrict aceptó metadatos no serializables")
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE audit_events RENAME TO audit_events_report_backup`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := f.pool.Exec(context.Background(), `ALTER TABLE audit_events_report_backup RENAME TO audit_events`); err != nil {
			t.Fatalf("restaurar audit_events: %v", err)
		}
	}()

	rec := f.serve(t, http.HandlerFunc(h.Export), f.adminID, http.MethodGet,
		"/api/v1/admin/reports/workers/export?format=pdf", "", map[string]string{"report": "workers"})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, se esperaba 500 si falla la auditoría", rec.Code)
	}
	if strings.HasPrefix(rec.Body.String(), "%PDF") {
		t.Fatal("se entregó el PDF aunque falló la auditoría")
	}

}

func TestReportsDateRangeUsesBusinessTimezone(t *testing.T) {
	f := newAccountFixture(t)
	worker2 := seedReportData(t, f)
	worker3 := helpers.SeedUser(t, f.pool, f.areaID, f.positionID, "active")
	worker4 := helpers.SeedUser(t, f.pool, f.areaID, f.positionID, "active")
	h := newReportsHandler(t, f)
	ctx := context.Background()
	for id, createdAt := range map[uuid.UUID]string{
		f.workerID: "2026-12-01T04:59:59Z", // 30/11 23:59:59 en America/Lima
		worker2:    "2026-12-01T05:00:00Z", // 01/12 00:00:00 en America/Lima
		worker3:    "2026-12-02T04:59:59Z", // 01/12 23:59:59 en America/Lima
		worker4:    "2026-12-02T05:00:00Z", // 02/12 00:00:00 en America/Lima
	} {
		if _, err := f.pool.Exec(ctx, `UPDATE users SET created_at=$2::timestamptz WHERE id=$1`, id, createdAt); err != nil {
			t.Fatal(err)
		}
	}
	preview := func(query string) (int, map[string]any) {
		rec := f.serve(t, http.HandlerFunc(h.Preview), f.adminID, http.MethodGet,
			"/api/v1/admin/reports/workers/preview?"+query, "", map[string]string{"report": "workers"})
		if rec.Code != http.StatusOK {
			return rec.Code, nil
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return rec.Code, payload
	}

	status, decemberFirst := preview("from=2026-12-01&to=2026-12-01")
	if status != http.StatusOK || int(decemberFirst["pagination"].(map[string]any)["total"].(float64)) != 2 {
		t.Fatalf("día completo Lima: status=%d payload=%v", status, decemberFirst)
	}
	status, previousDay := preview("from=2026-11-30&to=2026-11-30")
	if status != http.StatusOK || int(previousDay["pagination"].(map[string]any)["total"].(float64)) != 1 {
		t.Fatalf("día anterior Lima: status=%d payload=%v", status, previousDay)
	}
	status, rangeDecember := preview("from=2026-12-01&to=2026-12-02")
	if status != http.StatusOK || int(rangeDecember["pagination"].(map[string]any)["total"].(float64)) != 3 {
		t.Fatalf("rango Lima: status=%d payload=%v", status, rangeDecember)
	}
}
