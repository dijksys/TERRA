package downloads

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/google/uuid"

	"terra/internal/audit"
	"terra/internal/drive"
	"terra/internal/platform/apperr"
)

const (
	MaxManifestCSVItems = 50000
	MaxManifestPDFItems = 2500
)

type ManifestExport struct {
	Name        string
	ContentType string
	Reader      io.ReadSeeker
	Size        int64
	cleanup     func()
}

func (e *ManifestExport) Close() {
	if e != nil && e.cleanup != nil {
		e.cleanup()
	}
}

func (s *Service) ExportManifest(ctx context.Context, actorID uuid.UUID, admin bool, jobID uuid.UUID,
	format, ipHash string) (*ManifestExport, error) {
	if format != "csv" && format != "pdf" {
		return nil, apperr.BadRequest("Formato de exportación inválido. Use csv o pdf.")
	}
	job, err := s.Get(ctx, actorID, admin, jobID)
	if err != nil {
		return nil, err
	}
	generatedAt := time.Now().In(s.cfg.Timezone)

	var export *ManifestExport
	var records, links int
	if format == "csv" {
		export, records, links, err = s.buildCSVManifest(ctx, job)
	} else {
		export, records, links, err = s.buildPDFManifest(ctx, job, generatedAt)
	}
	if err != nil {
		return nil, err
	}
	if err := s.audit.RecordStrict(ctx, audit.Event{
		ActorUserID: &actorID, Action: "download_job.items.exported", TargetType: "download_job",
		TargetID: jobID.String(), IPHash: ipHash,
		Metadata: map[string]any{
			"job_id": jobID.String(), "format": format,
			"records": records, "links_available": links,
		},
	}); err != nil {
		export.Close()
		return nil, apperr.Internal(errors.New("no se pudo registrar la exportación del manifiesto"))
	}
	return export, nil
}

func validManifestLink(raw string) string {
	if valid, ok := drive.ValidWebViewLink(raw); ok {
		return valid
	}
	return ""
}

func (s *Service) buildCSVManifest(ctx context.Context, job *Job) (*ManifestExport, int, int, error) {
	tmp, err := os.CreateTemp("", "terra-manifest-*.csv")
	if err != nil {
		return nil, 0, 0, err
	}
	path := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(path)
	}
	records, links, err := writeCSVManifest(tmp, ctx, s, job, MaxManifestCSVItems)
	if err != nil {
		cleanup()
		return nil, 0, 0, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		return nil, 0, 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		_ = os.Remove(path)
		return nil, 0, 0, err
	}
	file, err := os.Open(path)
	if err != nil {
		_ = os.Remove(path)
		return nil, 0, 0, err
	}
	return &ManifestExport{
		Name: "TERRA-trabajo-" + job.ID.String() + ".csv", ContentType: "text/csv; charset=utf-8",
		Reader: file, Size: info.Size(), cleanup: func() {
			_ = file.Close()
			_ = os.Remove(path)
		},
	}, records, links, nil
}

func (s *Service) buildPDFManifest(ctx context.Context, job *Job, generatedAt time.Time) (*ManifestExport, int, int, error) {
	items := make([]ManifestItem, 0, 64)
	count, err := s.repo.IterateManifest(ctx, job.ID, MaxManifestPDFItems, func(item ManifestItem) error {
		item.SourceWebViewLink = validManifestLink(item.SourceWebViewLink)
		items = append(items, item)
		return nil
	})
	if err != nil {
		return nil, 0, 0, err
	}
	if count > MaxManifestPDFItems {
		return nil, 0, 0, apperr.BadRequest(fmt.Sprintf(
			"El trabajo contiene %d elementos y supera el límite de %d para exportación PDF. Use CSV para manifiestos mayores.",
			count, MaxManifestPDFItems))
	}
	links := 0
	for _, item := range items {
		if item.SourceWebViewLink != "" {
			links++
		}
	}
	data, err := buildManifestPDF(job, items, generatedAt, true)
	if err != nil {
		return nil, 0, 0, err
	}
	return &ManifestExport{
		Name: "TERRA-trabajo-" + job.ID.String() + ".pdf", ContentType: "application/pdf",
		Reader: bytes.NewReader(data), Size: int64(len(data)),
	}, count, links, nil
}
