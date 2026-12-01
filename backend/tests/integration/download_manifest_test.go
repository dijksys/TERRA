//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gpdf-dev/gpdf/pdf"

	"terra/internal/audit"
	"terra/internal/downloads"
	drivepkg "terra/internal/drive"
	"terra/tests/helpers"
)

type manifestFixture struct {
	*accountFixture
	jobID   uuid.UUID
	other   uuid.UUID
	connID  uuid.UUID
	repo    *downloads.Repository
	handler *downloads.Handler
}

func newManifestFixture(t *testing.T) *manifestFixture {
	t.Helper()
	f := newAccountFixture(t)
	helpers.SeedPolicy(t, f.pool, "2026-12")
	connID := helpers.SeedConnection(t, f.pool, f.workerID, "2026-12")
	if _, err := f.pool.Exec(context.Background(), `UPDATE drive_connections
		SET refresh_token_ciphertext='\x01' WHERE id=$1`, connID); err != nil {
		t.Fatal(err)
	}
	repo := downloads.NewRepository(f.pool)
	job, _, err := repo.Create(context.Background(), &downloads.Job{
		ID: uuid.New(), RequestedByUserID: f.workerID, DriveOwnerUserID: f.workerID,
		DriveConnectionID: connID, AreaID: f.areaID, PositionID: f.positionID,
		AreaName: "Área Uno", PositionName: "Cargo Uno", AreaSlug: "area-uno",
		PositionSlug: "cargo-uno", ScopeType: downloads.ScopeSelectedItems,
		IdempotencyKey: "manifest-test",
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	driveRepo := drivepkg.NewRepository(f.pool)
	nodeCompleted, err := driveRepo.UpsertNode(context.Background(), connID, drivepkg.RemoteFile{
		ID: "file-completed", Name: "Reporte, \"A\".pdf", MimeType: "application/pdf", CanDownload: true,
		WebViewLink: "https://drive.google.com/file/d/file-completed/view?usp=drivesdk&authuser=0",
	})
	if err != nil {
		t.Fatal(err)
	}
	nodePending, err := driveRepo.UpsertNode(context.Background(), connID, drivepkg.RemoteFile{
		ID: "file-pending", Name: "=SUMA(1,1).pdf", MimeType: "application/pdf", CanDownload: true,
		WebViewLink: "https://drive.google.com/file/d/file-pending/view?usp=drivesdk",
	})
	if err != nil {
		t.Fatal(err)
	}
	nodeSkipped, err := driveRepo.UpsertNode(context.Background(), connID, drivepkg.RemoteFile{
		ID: "file-skipped", Name: "Omitido.bin", MimeType: "application/octet-stream", CanDownload: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := repo.CreateItemWithSource(context.Background(), downloads.CreateItemInput{
		JobID: job.ID, DriveNodeID: nodeCompleted, RelativePath: "areas/x/Mi unidad/Reporte.pdf",
		Status: downloads.ItemPending, SourceWebViewLink: "https://drive.google.com/file/d/file-completed/view?usp=drivesdk&authuser=0",
	})
	if err != nil || !created {
		t.Fatalf("item completado: %v created=%v", err, created)
	}
	var completedItemID uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM download_items WHERE job_id=$1 AND drive_node_id=$2`,
		job.ID, nodeCompleted).Scan(&completedItemID); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkCompleted(context.Background(), job.ID, f.workerID, completedItemID, nodeCompleted,
		"areas/x/Mi unidad/Reporte.pdf", 2048, "abcdef", "", "rev", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateItemWithSource(context.Background(), downloads.CreateItemInput{
		JobID: job.ID, DriveNodeID: nodePending, RelativePath: "areas/x/Mi unidad/SUMA.pdf",
		Status: downloads.ItemPending, SourceWebViewLink: "https://drive.google.com/file/d/file-pending/view?usp=drivesdk",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateItemWithSource(context.Background(), downloads.CreateItemInput{
		JobID: job.ID, DriveNodeID: nodeSkipped, RelativePath: "areas/x/Mi unidad/Omitido.bin",
		Status: downloads.ItemSkipped, ErrorCode: "not_downloadable",
	}); err != nil {
		t.Fatal(err)
	}
	cfg := f.cfg
	cfg.Timezone, _ = time.LoadLocation("America/Lima")
	svc := downloads.NewService(cfg, repo, nil, f.users, nil, audit.NewRepository(f.pool))
	return &manifestFixture{
		accountFixture: f, jobID: job.ID, other: helpers.SeedUser(t, f.pool, f.areaID, f.positionID, "active"),
		connID: connID, repo: repo, handler: downloads.NewHandler(svc, repo, cfg, "ip-secret"),
	}
}

func (f *manifestFixture) export(t *testing.T, actor uuid.UUID, format string) (int, http.Header, []byte) {
	t.Helper()
	rec := f.serve(t, http.HandlerFunc(f.handler.ExportItems), actor, http.MethodGet,
		"/api/v1/download-jobs/"+f.jobID.String()+"/items/export?format="+format,
		"", map[string]string{"id": f.jobID.String()})
	return rec.Code, rec.Header(), rec.Body.Bytes()
}

func TestDownloadItemsExposeOriginalWebViewLink(t *testing.T) {
	f := newManifestFixture(t)
	rec := f.serve(t, http.HandlerFunc(f.handler.Items), f.workerID, http.MethodGet,
		"/api/v1/download-jobs/"+f.jobID.String()+"/items", "", map[string]string{"id": f.jobID.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("items status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Data []downloads.Item `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data) != 3 {
		t.Fatalf("items=%d", len(payload.Data))
	}
	links := 0
	for _, item := range payload.Data {
		if item.SourceWebViewLink != "" {
			links++
			if item.Status == downloads.ItemCompleted && item.StoredFileID == nil {
				t.Fatalf("item completado sin archivo: %+v", item)
			}
		}
	}
	if links != 2 {
		t.Fatalf("enlaces=%d, se esperaban 2", links)
	}
	if status, _, _ := f.export(t, f.other, "csv"); status != http.StatusForbidden {
		t.Fatalf("trabajador ajeno status=%d", status)
	}
}

func TestDownloadManifestCSVIncludesAllItemsAndOriginalURLs(t *testing.T) {
	f := newManifestFixture(t)
	status, headers, body := f.export(t, f.workerID, "csv")
	if status != http.StatusOK || headers.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("csv status=%d type=%s", status, headers.Get("Content-Type"))
	}
	if !strings.Contains(headers.Get("Content-Disposition"), "TERRA-trabajo-"+f.jobID.String()+".csv") {
		t.Fatalf("content disposition: %s", headers.Get("Content-Disposition"))
	}
	text := string(body)
	if !strings.HasPrefix(text, "\xEF\xBB\xBF") || !strings.Contains(text, "google_file_id") || !strings.Contains(text, "source_web_view_link") {
		t.Fatalf("cabecera CSV inesperada: %q", text[:min(len(text), 200)])
	}
	if !strings.Contains(text, "file-completed") || !strings.Contains(text, "file-pending") || !strings.Contains(text, "file-skipped") {
		t.Fatal("el CSV no incluye todos los elementos")
	}
	if !strings.Contains(text, "https://drive.google.com/file/d/file-completed/view?usp=drivesdk&authuser=0") {
		t.Fatal("el CSV no conserva la URL original exacta")
	}
	if !strings.Contains(text, "'=SUMA(1,1).pdf") {
		t.Fatal("el CSV no neutralizó la inyección de fórmula")
	}
	var events int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events
		WHERE action='download_job.items.exported' AND target_id=$1`, f.jobID.String()).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("eventos de auditoría=%d", events)
	}
	var metadata []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT metadata_json FROM audit_events
		WHERE action='download_job.items.exported' ORDER BY id DESC LIMIT 1`).Scan(&metadata); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(metadata), "drive.google.com") || strings.Contains(string(metadata), "refresh") {
		t.Fatalf("la auditoría expuso una URL o credencial: %s", metadata)
	}
}

func TestDownloadManifestPDFContainsClickableOriginalLinks(t *testing.T) {
	f := newManifestFixture(t)
	status, headers, body := f.export(t, f.adminID, "pdf")
	if status != http.StatusOK || headers.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(body, []byte("%PDF")) {
		t.Fatalf("pdf status=%d type=%s", status, headers.Get("Content-Type"))
	}
	reader, err := pdf.NewReader(body)
	if err != nil {
		t.Fatal(err)
	}
	if pages, err := reader.PageCount(); err != nil || pages < 1 {
		t.Fatalf("páginas=%d err=%v", pages, err)
	}
	raw := string(body)
	if !strings.Contains(raw, "/Subtype /Link") || !strings.Contains(raw, "/S /URI") {
		t.Fatal("el PDF no contiene anotaciones /Link con acción /URI")
	}
	if !strings.Contains(raw, "https://drive.google.com/file/d/file-completed/view?usp=drivesdk&authuser=0") {
		t.Fatal("el PDF no conserva la URL original")
	}
	if strings.Contains(raw, "file-skipped/view") {
		t.Fatal("se inventó una URL para un archivo sin enlace")
	}
	if !strings.Contains(raw, "Manifiesto de archivos") || !strings.Contains(raw, "Reporte, \"A\".pdf") {
		t.Fatal("el PDF no incluye título o nombre con caracteres especiales")
	}
}

func TestDownloadManifestRejectsInvalidFormatAndFailedAudit(t *testing.T) {
	f := newManifestFixture(t)
	if status, _, _ := f.export(t, f.workerID, "xlsx"); status != http.StatusBadRequest {
		t.Fatalf("formato inválido status=%d", status)
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE audit_events RENAME TO audit_events_manifest_backup`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := f.pool.Exec(context.Background(), `ALTER TABLE audit_events_manifest_backup RENAME TO audit_events`); err != nil {
			t.Fatalf("restaurar auditoría: %v", err)
		}
	}()
	status, _, body := f.export(t, f.workerID, "csv")
	if status != http.StatusInternalServerError || strings.Contains(string(body), "google_file_id") {
		t.Fatalf("exportación sin auditoría: status=%d", status)
	}
}

func TestDriveRepositoryRejectsInvalidOrFabricatedLinks(t *testing.T) {
	f := newManifestFixture(t)
	ctx := context.Background()
	driveRepo := drivepkg.NewRepository(f.pool)
	for index, raw := range []string{
		"http://drive.google.com/file/d/x/view",
		"https://evil.example/file/d/x/view",
		"https://user:pass@drive.google.com/file/d/x/view",
		"javascript:alert(1)",
		"",
	} {
		googleID := "bad-" + strconv.Itoa(index)
		if _, err := driveRepo.UpsertNode(ctx, f.connID, drivepkg.RemoteFile{
			ID: googleID, Name: "x", MimeType: "application/pdf", WebViewLink: raw,
		}); err != nil {
			t.Fatal(err)
		}
		node, err := driveRepo.GetNode(ctx, f.connID, googleID)
		if err != nil || node.WebViewLink != "" {
			t.Fatalf("enlace inválido persistido %q: %+v err=%v", raw, node, err)
		}
	}
	if valid, ok := drivepkg.ValidWebViewLink("https://drive.google.com/file/d/x/view?usp=sharing"); !ok || valid != "https://drive.google.com/file/d/x/view?usp=sharing" {
		t.Fatal("no se conservó la URL válida con parámetros")
	}
}

func TestCreateItemPreservesHistoricalSourceLink(t *testing.T) {
	f := newManifestFixture(t)
	ctx := context.Background()
	driveRepo := drivepkg.NewRepository(f.pool)
	nodeID, err := driveRepo.UpsertNode(ctx, f.connID, drivepkg.RemoteFile{
		ID: "file-historical", Name: "Histórico.pdf", MimeType: "application/pdf", CanDownload: true,
		WebViewLink: "https://drive.google.com/file/d/file-historical/view?usp=drivesdk",
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.repo.CreateItemWithSource(ctx, downloads.CreateItemInput{
		JobID: f.jobID, DriveNodeID: nodeID, RelativePath: "areas/x/Mi unidad/Histórico.pdf",
		Status: downloads.ItemPending,
	})
	if err != nil || !first {
		t.Fatalf("crear: %v created=%v", err, first)
	}
	firstLink := "https://drive.google.com/file/d/file-historical/view?usp=drivesdk&authuser=0"
	created, err := f.repo.CreateItemWithSource(ctx, downloads.CreateItemInput{
		JobID: f.jobID, DriveNodeID: nodeID, RelativePath: "areas/x/Mi unidad/Histórico.pdf",
		Status: downloads.ItemPending, SourceWebViewLink: firstLink,
	})
	if err != nil || created {
		t.Fatalf("completar enlace: %v created=%v", err, created)
	}
	created, err = f.repo.CreateItemWithSource(ctx, downloads.CreateItemInput{
		JobID: f.jobID, DriveNodeID: nodeID, RelativePath: "areas/x/Mi unidad/Histórico.pdf",
		Status: downloads.ItemPending, SourceWebViewLink: "https://drive.google.com/file/d/other/view",
	})
	if err != nil || created {
		t.Fatalf("segundo enlace: %v created=%v", err, created)
	}
	var link string
	if err := f.pool.QueryRow(ctx, `SELECT COALESCE(source_web_view_link,'') FROM download_items
		WHERE job_id=$1 AND drive_node_id=$2`, f.jobID, nodeID).Scan(&link); err != nil {
		t.Fatal(err)
	}
	if link != firstLink {
		t.Fatalf("se sobrescribió el enlace histórico: %q", link)
	}
	var columnDefault *string
	if err := f.pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns
		WHERE table_name='download_items' AND column_name='source_web_view_link'`).Scan(&columnDefault); err != nil {
		t.Fatal(err)
	}
	if columnDefault != nil {
		t.Fatalf("la migración 0012 añadió un default inesperado: %v", *columnDefault)
	}
}
