package downloads

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"time"
	"unicode"

	"terra/internal/platform/apperr"
)

var manifestCSVHeader = []string{
	"job_id", "download_item_id", "drive_node_id", "google_file_id", "stored_file_id",
	"file_name", "downloaded_file_name", "mime_type", "status", "source_web_view_link",
	"size_bytes", "sha256", "attempt_count", "started_at", "finished_at",
}

func writeCSVManifest(w io.Writer, ctx context.Context, s *Service, job *Job, limit int) (int, int, error) {
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return 0, 0, err
	}
	writer := csv.NewWriter(w)
	if err := writer.Write(manifestCSVHeader); err != nil {
		return 0, 0, err
	}
	links := 0
	records := 0
	count, err := s.repo.IterateManifest(ctx, job.ID, limit, func(item ManifestItem) error {
		records++
		item.SourceWebViewLink = validManifestLink(item.SourceWebViewLink)
		if item.SourceWebViewLink != "" {
			links++
		}
		storedID := ""
		if item.StoredFileID != nil {
			storedID = item.StoredFileID.String()
		}
		size := ""
		if item.SizeBytes != nil {
			size = strconv.FormatInt(*item.SizeBytes, 10)
		}
		row := []string{
			job.ID.String(), item.ID.String(), item.DriveNodeID.String(), item.GoogleFileID,
			storedID, csvSafe(item.Name), csvSafe(item.DownloadedFileName), csvSafe(item.MimeType), item.Status,
			item.SourceWebViewLink, size, item.SHA256, strconv.Itoa(item.AttemptCount),
			manifestTime(item.StartedAt, s.cfg.Timezone), manifestTime(item.FinishedAt, s.cfg.Timezone),
		}
		return writer.Write(row)
	})
	if err != nil {
		return 0, 0, err
	}
	if count > limit {
		return 0, 0, apperr.BadRequest(fmt.Sprintf(
			"El trabajo contiene %d elementos y supera el límite de %d para exportación CSV.",
			count, limit))
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return 0, 0, err
	}
	return records, links, nil
}

func csvSafe(value string) string {
	if value == "" {
		return value
	}
	runes := []rune(value)
	switch runes[0] {
	case '\t', '\r', '\n':
		return "'" + value
	}
	if unicode.IsControl(runes[0]) {
		return "'" + value
	}
	index := 0
	for index < len(runes) && unicode.IsSpace(runes[index]) {
		index++
	}
	if index < len(runes) {
		switch runes[index] {
		case '=', '+', '-', '@':
			return "'" + value
		}
	}
	return value
}

func manifestTime(value *time.Time, location *time.Location) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.In(location).Format(time.RFC3339)
}
