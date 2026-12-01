package downloads

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gpdf-dev/gpdf/pdf"
)

func TestManifestPDFMultiPageLinksAndSpanishCharacters(t *testing.T) {
	job := &Job{
		ID: uuid.New(), Status: JobCompleted, ScopeType: ScopeSelectedItems,
		DriveOwnerName: "María Fernández", RequestedByName: "José Núñez",
		AreaName: "Recursos Humanos", PositionName: "Analista",
	}
	items := make([]ManifestItem, 0, 120)
	for index := 0; index < 120; index++ {
		item := ManifestItem{Item: Item{
			ID: uuid.New(), JobID: job.ID, DriveNodeID: uuid.New(),
			GoogleFileID: fmt.Sprintf("file-%03d", index),
			Name:         fmt.Sprintf("Informe áéíóú ñÑ ¿¡ %03d.pdf", index),
			MimeType:     "application/pdf", Status: ItemCompleted, AttemptCount: 1,
			SourceWebViewLink: fmt.Sprintf("https://drive.google.com/file/d/file-%03d/view?usp=drivesdk&authuser=0", index),
		}}
		if index == 0 {
			item.SourceWebViewLink = ""
		}
		items = append(items, item)
	}
	generated := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("America/Lima", -5*60*60))
	data, err := buildManifestPDF(job, items, generated, false)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := pdf.NewReader(data)
	if err != nil {
		t.Fatal(err)
	}
	if pages, err := reader.PageCount(); err != nil || pages < 3 {
		t.Fatalf("páginas=%d err=%v", pages, err)
	}
	raw := string(data)
	if !strings.Contains(raw, "/Subtype /Link") || !strings.Contains(raw, "/S /URI") {
		t.Fatal("faltan anotaciones de enlace")
	}
	if !strings.Contains(raw, "https://drive.google.com/file/d/file-001/view?usp=drivesdk&authuser=0") {
		t.Fatal("la URL original no se conservó completa")
	}
	if !strings.Contains(raw, "Mar\xeda Fern") || !strings.Contains(raw, "\xf1\xd1") || !strings.Contains(raw, "\xbf\xa1") {
		t.Fatal("el PDF no conserva caracteres españoles")
	}
	if strings.Contains(raw, "file-000/view") {
		t.Fatal("se generó un enlace para un elemento sin URL")
	}
}

func TestCSVSafePreventsFormulaInjection(t *testing.T) {
	for _, value := range []string{"=1+1", "+cmd", "-2+3", "@SUM", "\tvalor", "\rvalor"} {
		if got := csvSafe(value); !strings.HasPrefix(got, "'") {
			t.Fatalf("%q no fue neutralizado: %q", value, got)
		}
	}
	url := "https://drive.google.com/file/d/x/view?usp=sharing"
	if got := csvSafe(url); got != url {
		t.Fatalf("la URL se modificó: %q", got)
	}
	if !bytes.Contains([]byte(csvSafe("texto")), []byte("texto")) {
		t.Fatal("texto normal alterado")
	}
}
