package downloads

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gpdf-dev/gpdf"
	"github.com/gpdf-dev/gpdf/document"
	"github.com/gpdf-dev/gpdf/pdf"
	"github.com/gpdf-dev/gpdf/template"
)

func buildManifestPDF(job *Job, items []ManifestItem, generatedAt time.Time, compress bool) ([]byte, error) {
	doc := gpdf.NewDocument(
		gpdf.WithPageSize(document.A4.Landscape()),
		gpdf.WithMargins(document.UniformEdges(document.Mm(12))),
		gpdf.WithDefaultFont("Helvetica", 8),
		gpdf.WithMetadata(document.DocumentMetadata{
			Title:  "TERRA · Manifiesto del trabajo " + job.ID.String(),
			Author: "TERRA", Subject: "Manifiesto de archivos", Creator: "TERRA",
		}),
		gpdf.WithWriterSetup(func(writer *pdf.Writer) { writer.SetCompression(compress) }),
	)
	green := pdf.RGBHex(0x047857)
	soft := pdf.RGBHex(0xF1F5F9)
	doc.Header(func(page *template.PageBuilder) {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(8, func(col *template.ColBuilder) {
				col.Text("TERRA", template.Bold(), template.FontSize(10), template.TextColor(green))
			})
			row.Col(4, func(col *template.ColBuilder) {
				col.Text("Manifiesto de archivos", template.AlignRight(), template.FontSize(8), template.TextColor(pdf.Gray(0.5)))
			})
		})
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(12, func(col *template.ColBuilder) {
				col.Line(template.LineColor(green))
				col.Spacer(document.Mm(2))
			})
		})
	})
	doc.Footer(func(page *template.PageBuilder) {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(8, func(col *template.ColBuilder) {
				col.Text("Documento generado por TERRA · Los enlaces abren el archivo original en Google Drive.",
					template.FontSize(7), template.TextColor(pdf.Gray(0.5)))
			})
			row.Col(4, func(col *template.ColBuilder) {
				col.PageNumber(template.AlignRight(), template.FontSize(7), template.TextColor(pdf.Gray(0.5)))
			})
		})
	})

	page := doc.AddPage()
	page.AutoRow(func(row *template.RowBuilder) {
		row.Col(12, func(col *template.ColBuilder) {
			col.Text("Manifiesto de archivos del trabajo", template.FontSize(19), template.Bold(), template.TextColor(green))
			col.Spacer(document.Mm(2))
			col.Text("Trabajo: "+job.ID.String(), template.FontSize(9))
			col.Text("Generado: "+generatedAt.Format("02/01/2006 15:04"), template.FontSize(8), template.TextColor(pdf.Gray(0.45)))
			col.Text("Estado: "+job.Status+" · Alcance: "+job.ScopeType, template.FontSize(8))
			col.Text("Propietario: "+job.DriveOwnerName+" · Solicitante: "+job.RequestedByName, template.FontSize(8))
			col.Text("Área: "+job.AreaName+" · Cargo: "+job.PositionName, template.FontSize(8))
			col.Spacer(document.Mm(4))
		})
	})

	counts := map[string]int{}
	links := 0
	for _, item := range items {
		counts[item.Status]++
		if item.SourceWebViewLink != "" {
			links++
		}
	}
	summary := [][2]string{
		{"Total de archivos", strconv.Itoa(len(items))},
		{"Completados", strconv.Itoa(counts[ItemCompleted])},
		{"Pendientes", strconv.Itoa(counts[ItemPending] + counts[ItemDownloading] + counts[ItemRetrying])},
		{"Fallidos", strconv.Itoa(counts[ItemFailed])},
		{"Omitidos", strconv.Itoa(counts[ItemSkipped])},
		{"Cancelados", strconv.Itoa(counts[ItemCancelled])},
		{"Con enlace original", strconv.Itoa(links)},
		{"Sin enlace original", strconv.Itoa(len(items) - links)},
	}
	page.AutoRow(func(row *template.RowBuilder) {
		row.Col(12, func(col *template.ColBuilder) {
			col.Text("Resumen", template.FontSize(13), template.Bold())
			col.Spacer(document.Mm(2))
		})
	})
	for _, entry := range summary {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(8, func(col *template.ColBuilder) {
				col.Text(entry[0], template.FontSize(8))
			})
			row.Col(4, func(col *template.ColBuilder) {
				col.Text(entry[1], template.AlignRight(), template.FontSize(8), template.Bold())
			})
		})
	}
	page.AutoRow(func(row *template.RowBuilder) {
		row.Col(12, func(col *template.ColBuilder) {
			col.Spacer(document.Mm(5))
			col.Text("Detalle por archivo", template.FontSize(13), template.Bold())
			col.Spacer(document.Mm(2))
		})
	})

	if len(items) == 0 {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(12, func(col *template.ColBuilder) {
				col.Text("El trabajo no contiene archivos registrados.", template.FontSize(9), template.TextColor(pdf.Gray(0.45)))
			})
		})
	}
	for index, item := range items {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(12, func(col *template.ColBuilder) {
				if item.SourceWebViewLink != "" {
					col.Link(item.Name, item.SourceWebViewLink, template.FontSize(9), template.Bold())
				} else {
					col.Text(item.Name, template.FontSize(9), template.Bold())
				}
				col.Text("ID Google Drive: "+item.GoogleFileID, template.FontSize(7), template.TextColor(pdf.Gray(0.35)))
				col.Text("Nodo interno: "+item.DriveNodeID.String()+" · Elemento: "+item.ID.String(), template.FontSize(7), template.TextColor(pdf.Gray(0.35)))
				stored := "—"
				if item.StoredFileID != nil {
					stored = item.StoredFileID.String()
				}
				col.Text("Archivo TERRA: "+stored, template.FontSize(7), template.TextColor(pdf.Gray(0.35)))
				col.Text(fmt.Sprintf("MIME: %s · Estado: %s · Tamaño: %s", item.MimeType, item.Status, manifestSize(item.SizeBytes)), template.FontSize(8))
				if item.SourceWebViewLink != "" {
					col.Link("Abrir en Google Drive", item.SourceWebViewLink, template.FontSize(8))
				} else {
					col.Text("Sin enlace original disponible.", template.FontSize(8), template.TextColor(pdf.Gray(0.45)))
				}
				if index < len(items)-1 {
					col.Spacer(document.Mm(1))
					col.Line(template.LineColor(soft))
					col.Spacer(document.Mm(1))
				}
			})
		})
	}
	data, err := doc.Generate()
	if err != nil {
		return nil, err
	}
	return data, nil
}

func manifestSize(value *int64) string {
	if value == nil {
		return "No disponible"
	}
	n := *value
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " B"
	}
	units := []string{"KB", "MB", "GB", "TB"}
	size := float64(n)
	unit := "B"
	for _, candidate := range units {
		size /= 1024
		unit = candidate
		if size < 1024 {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", size, unit)
}
