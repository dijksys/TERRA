//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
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
	var actor uuid.UUID
	var targetType, targetID string
	var metadata []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events
		WHERE action='download_job.items.exported' AND target_id=$1`, f.jobID.String()).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("eventos de auditoría=%d", events)
	}
	if err := f.pool.QueryRow(context.Background(), `SELECT actor_user_id, target_type, target_id, metadata_json
		FROM audit_events WHERE action='download_job.items.exported' ORDER BY id DESC LIMIT 1`).
		Scan(&actor, &targetType, &targetID, &metadata); err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	_ = json.Unmarshal(metadata, &meta)
	if actor != f.workerID || targetType != "download_job" || targetID != f.jobID.String() ||
		meta["format"] != "csv" || meta["records"] != float64(3) || meta["links_available"] != float64(2) {
		t.Fatalf("evento CSV inesperado: actor=%s target=%s/%s meta=%v", actor, targetType, targetID, meta)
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
	var actor uuid.UUID
	var targetType, targetID string
	var metadata []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT actor_user_id, target_type, target_id, metadata_json
		FROM audit_events WHERE action='download_job.items.exported' ORDER BY id DESC LIMIT 1`).
		Scan(&actor, &targetType, &targetID, &metadata); err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	_ = json.Unmarshal(metadata, &meta)
	if actor != f.adminID || targetType != "download_job" || targetID != f.jobID.String() ||
		meta["format"] != "pdf" || meta["records"] != float64(3) || meta["links_available"] != float64(2) {
		t.Fatalf("evento PDF inesperado: actor=%s target=%s/%s meta=%v", actor, targetType, targetID, meta)
	}
	if strings.Contains(string(metadata), "drive.google.com") || strings.Contains(string(metadata), "refresh") {
		t.Fatalf("la auditoría PDF expuso una URL o credencial: %s", metadata)
	}
}

func TestDownloadManifestRejectsInvalidFormatAndUnknownJob(t *testing.T) {
	f := newManifestFixture(t)
	if status, _, _ := f.export(t, f.workerID, "xlsx"); status != http.StatusBadRequest {
		t.Fatalf("formato inválido status=%d", status)
	}
	random := uuid.New()
	rec := f.serve(t, http.HandlerFunc(f.handler.ExportItems), f.workerID, http.MethodGet,
		"/api/v1/download-jobs/"+random.String()+"/items/export?format=csv", "", map[string]string{"id": random.String()})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("UUID manipulado status=%d", rec.Code)
	}
}

func TestDownloadManifestAuditFailureDoesNotDeliverFiles(t *testing.T) {
	for _, format := range []string{"csv", "pdf"} {
		t.Run(format, func(t *testing.T) {
			f := newManifestFixture(t)
			before, _ := filepath.Glob(filepath.Join(os.TempDir(), "terra-manifest-*.csv"))
			if _, err := f.pool.Exec(context.Background(), `ALTER TABLE audit_events RENAME TO audit_events_manifest_backup`); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if _, err := f.pool.Exec(context.Background(), `ALTER TABLE audit_events_manifest_backup RENAME TO audit_events`); err != nil {
					t.Fatalf("restaurar auditoría: %v", err)
				}
			}()
			status, _, body := f.export(t, f.workerID, format)
			if status != http.StatusInternalServerError {
				t.Fatalf("status=%d, se esperaba 500", status)
			}
			text := string(body)
			if strings.HasPrefix(text, "%PDF") || strings.Contains(text, "google_file_id") ||
				strings.Contains(text, "audit_events") || strings.Contains(text, "SQLSTATE") {
				t.Fatalf("se filtró o entregó contenido: %q", text[:min(len(text), 200)])
			}
			after, _ := filepath.Glob(filepath.Join(os.TempDir(), "terra-manifest-*.csv"))
			if len(after) > len(before) {
				t.Fatalf("quedaron archivos temporales: %v", after)
			}
		})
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

func TestDownloadManifestAuditVisibilityByRole(t *testing.T) {
	f := newManifestFixture(t)
	if status, _, _ := f.export(t, f.adminID, "csv"); status != http.StatusOK {
		t.Fatalf("export admin=%d", status)
	}
	if status, _, _ := f.export(t, f.readOnlyID, "pdf"); status != http.StatusOK {
		t.Fatalf("export solo lectura=%d", status)
	}
	if status, _, _ := f.export(t, f.moderatorID, "csv"); status != http.StatusOK {
		t.Fatalf("export moderador=%d", status)
	}
	if status, _, _ := f.export(t, f.workerID, "csv"); status != http.StatusOK {
		t.Fatalf("export trabajador=%d", status)
	}

	for _, actor := range []uuid.UUID{f.adminID, f.readOnlyID, f.moderatorID} {
		status, payload, raw := listAudit(t, f.accountFixture, actor, "?page=1&page_size=100&action=download_job.items.exported")
		if status != http.StatusOK || payload.Pagination.Total != 4 || len(payload.Data) != 4 {
			t.Fatalf("auditoría actor %s: status=%d total=%d len=%d", actor, status, payload.Pagination.Total, len(payload.Data))
		}
		for _, event := range payload.Data {
			if event.TargetType != "download_job" || event.TargetID != f.jobID.String() {
				t.Fatalf("objetivo inesperado: %+v", event)
			}
			if event.Metadata["format"] == nil || event.Metadata["records"] == nil || event.Metadata["links_available"] == nil {
				t.Fatalf("metadatos incompletos: %+v", event.Metadata)
			}
			if _, exists := event.Metadata["url"]; exists {
				t.Fatal("la auditoría expuso una URL")
			}
		}
		if strings.Contains(raw, "drive.google.com") || strings.Contains(raw, "refresh_token") {
			t.Fatalf("auditoría %s expuso datos sensibles", actor)
		}
	}
	status, page, _ := listAudit(t, f.accountFixture, f.adminID, "?page=1&page_size=1&action=download_job.items.exported")
	if status != http.StatusOK || page.Pagination.Total != 4 || len(page.Data) != 1 {
		t.Fatalf("paginación auditoría: status=%d total=%d len=%d", status, page.Pagination.Total, len(page.Data))
	}
	if status, _, _ := listAudit(t, f.accountFixture, f.workerID, "?page=1&page_size=10"); status != http.StatusForbidden {
		t.Fatalf("trabajador auditoría status=%d", status)
	}
}

func TestDriveNodePreservesLastValidWebViewLink(t *testing.T) {
	f := newManifestFixture(t)
	ctx := context.Background()
	repo := drivepkg.NewRepository(f.pool)
	original := "https://drive.google.com/file/d/preserve/view?usp=drivesdk&authuser=0"
	if _, err := repo.UpsertNode(ctx, f.connID, drivepkg.RemoteFile{
		ID: "preserve", Name: "Preservar.pdf", MimeType: "application/pdf", WebViewLink: original,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpsertNode(ctx, f.connID, drivepkg.RemoteFile{
		ID: "preserve", Name: "Preservar.pdf", MimeType: "application/pdf",
	}); err != nil {
		t.Fatal(err)
	}
	node, err := repo.GetNode(ctx, f.connID, "preserve")
	if err != nil || node.WebViewLink != original {
		t.Fatalf("el enlace se perdió al omitir webViewLink: %+v err=%v", node, err)
	}
	updated := "https://drive.google.com/file/d/preserve/view?usp=sharing"
	if _, err := repo.UpsertNode(ctx, f.connID, drivepkg.RemoteFile{
		ID: "preserve", Name: "Preservar.pdf", MimeType: "application/pdf", WebViewLink: updated,
	}); err != nil {
		t.Fatal(err)
	}
	node, _ = repo.GetNode(ctx, f.connID, "preserve")
	if node.WebViewLink != updated {
		t.Fatalf("no se actualizó el enlace válido: %q", node.WebViewLink)
	}
	if _, err := repo.UpsertNode(ctx, f.connID, drivepkg.RemoteFile{
		ID: "preserve", Name: "Preservar.pdf", MimeType: "application/pdf", WebViewLink: "https://evil.example/x",
	}); err != nil {
		t.Fatal(err)
	}
	node, _ = repo.GetNode(ctx, f.connID, "preserve")
	if node.WebViewLink != updated {
		t.Fatalf("un enlace inválido sustituyó al válido: %q", node.WebViewLink)
	}
}

func TestEffectiveSourceLinkFallbackReachesAPIAndExports(t *testing.T) {
	f := newManifestFixture(t)
	ctx := context.Background()
	driveRepo := drivepkg.NewRepository(f.pool)

	original := "https://drive.google.com/file/d/folder-file/view?usp=drivesdk&authuser=0"
	nodeID, link, err := driveRepo.UpsertNodeWithLink(ctx, f.connID, drivepkg.RemoteFile{
		ID: "folder-file", Name: "Carpeta.pdf", MimeType: "application/pdf", CanDownload: true,
		WebViewLink: original,
	})
	if err != nil || link != original {
		t.Fatalf("A: link=%q err=%v", link, err)
	}
	if _, link, err = driveRepo.UpsertNodeWithLink(ctx, f.connID, drivepkg.RemoteFile{
		ID: "folder-file", Name: "Carpeta.pdf", MimeType: "application/pdf", CanDownload: true,
	}); err != nil || link != original {
		t.Fatalf("B/G: se perdió el enlace conocido: %q err=%v", link, err)
	}
	if _, err := f.repo.CreateItemWithSource(ctx, downloads.CreateItemInput{
		JobID: f.jobID, DriveNodeID: nodeID, RelativePath: "areas/x/Mi unidad/Carpeta.pdf",
		Status: downloads.ItemSkipped, ErrorCode: "not_downloadable", SourceWebViewLink: link,
	}); err != nil {
		t.Fatal(err)
	}

	updated := "https://drive.google.com/file/d/new-file/view?usp=sharing"
	newNode, newLink, err := driveRepo.UpsertNodeWithLink(ctx, f.connID, drivepkg.RemoteFile{
		ID: "new-file", Name: "Nuevo.pdf", MimeType: "application/pdf", CanDownload: true,
		WebViewLink: updated,
	})
	if err != nil || newLink != updated {
		t.Fatalf("C: link=%q err=%v", newLink, err)
	}
	if _, err := f.repo.CreateItemWithSource(ctx, downloads.CreateItemInput{
		JobID: f.jobID, DriveNodeID: newNode, RelativePath: "areas/x/Mi unidad/Nuevo.pdf",
		Status: downloads.ItemPending, SourceWebViewLink: newLink,
	}); err != nil {
		t.Fatal(err)
	}

	emptyNode, emptyLink, err := driveRepo.UpsertNodeWithLink(ctx, f.connID, drivepkg.RemoteFile{
		ID: "no-link", Name: "Sin enlace.bin", MimeType: "application/octet-stream",
	})
	if err != nil || emptyLink != "" {
		t.Fatalf("D: link=%q err=%v", emptyLink, err)
	}
	if _, err := f.repo.CreateItemWithSource(ctx, downloads.CreateItemInput{
		JobID: f.jobID, DriveNodeID: emptyNode, RelativePath: "areas/x/Mi unidad/Sin enlace.bin",
		Status: downloads.ItemSkipped, ErrorCode: "not_downloadable",
	}); err != nil {
		t.Fatal(err)
	}

	var storedOriginal, storedNew, storedEmpty string
	for id, target := range map[uuid.UUID]*string{nodeID: &storedOriginal, newNode: &storedNew, emptyNode: &storedEmpty} {
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(source_web_view_link,'') FROM download_items
			WHERE job_id=$1 AND drive_node_id=$2`, f.jobID, id).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if storedOriginal != original || storedNew != updated || storedEmpty != "" {
		t.Fatalf("snapshots: %q %q %q", storedOriginal, storedNew, storedEmpty)
	}

	rec := f.serve(t, http.HandlerFunc(f.handler.Items), f.workerID, http.MethodGet,
		"/api/v1/download-jobs/"+f.jobID.String()+"/items", "", map[string]string{"id": f.jobID.String()})
	if rec.Code != http.StatusOK {
		t.Fatalf("items status=%d", rec.Code)
	}
	var payload struct {
		Data []downloads.Item `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	apiLinks := map[string]string{}
	for _, item := range payload.Data {
		apiLinks[item.GoogleFileID] = item.SourceWebViewLink
	}
	if apiLinks["folder-file"] != original || apiLinks["new-file"] != updated || apiLinks["no-link"] != "" {
		t.Fatalf("API links=%v", apiLinks)
	}

	if status, _, csvBody := f.export(t, f.workerID, "csv"); status != http.StatusOK ||
		!strings.Contains(string(csvBody), original) || !strings.Contains(string(csvBody), updated) {
		t.Fatalf("CSV no recibió los enlaces efectivos: status=%d", status)
	}
	status, _, pdfBody := f.export(t, f.workerID, "pdf")
	if status != http.StatusOK || !strings.Contains(string(pdfBody), original) || !strings.Contains(string(pdfBody), updated) {
		t.Fatalf("PDF no recibió los enlaces efectivos: status=%d", status)
	}
}
