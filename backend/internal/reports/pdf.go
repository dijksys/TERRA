package reports

import (
	"fmt"
	"time"

	"github.com/gpdf-dev/gpdf"
	"github.com/gpdf-dev/gpdf/document"
	"github.com/gpdf-dev/gpdf/pdf"
	"github.com/gpdf-dev/gpdf/template"
)

func buildPDF(table *tableData) ([]byte, error) {
	return buildPDFDocument(table, true)
}

func buildPDFDocument(table *tableData, compress bool) ([]byte, error) {
	size := document.A4
	if len(table.columns) > 6 {
		size = document.A4.Landscape()
	}
	doc := gpdf.NewDocument(
		gpdf.WithPageSize(size),
		gpdf.WithMargins(document.UniformEdges(document.Mm(15))),
		gpdf.WithDefaultFont("Helvetica", 8),
		gpdf.WithMetadata(document.DocumentMetadata{
			Title: "TERRA · " + table.title, Author: "TERRA",
			Subject: "Informe institucional", Creator: "TERRA",
		}),
		gpdf.WithWriterSetup(func(writer *pdf.Writer) {
			writer.SetCompression(compress)
		}),
	)

	green := pdf.RGBHex(0x047857)
	soft := pdf.RGBHex(0xF1F5F9)
	doc.Header(func(page *template.PageBuilder) {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(8, func(col *template.ColBuilder) {
				col.Text("TERRA", template.Bold(), template.FontSize(10), template.TextColor(green))
			})
			row.Col(4, func(col *template.ColBuilder) {
				col.Text("Informe institucional", template.AlignRight(), template.FontSize(8), template.TextColor(pdf.Gray(0.5)))
			})
		})
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(12, func(col *template.ColBuilder) {
				col.Line(template.LineColor(green))
				col.Spacer(document.Mm(3))
			})
		})
	})
	doc.Footer(func(page *template.PageBuilder) {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(8, func(col *template.ColBuilder) {
				col.Text("Documento generado por TERRA · Información institucional",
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
			col.Text(table.title, template.FontSize(20), template.Bold(), template.TextColor(green))
			col.Spacer(document.Mm(2))
			col.Text("Periodo: "+table.period, template.FontSize(9))
			col.Text("Área: "+table.area+" · Alcance: "+table.scope, template.FontSize(9))
			col.Text("Generado: "+table.generatedAt.Format("02/01/2006 15:04"), template.FontSize(9), template.TextColor(pdf.Gray(0.45)))
			col.Spacer(document.Mm(5))
		})
	})

	if len(table.summary) > 0 {
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(12, func(col *template.ColBuilder) {
				col.Text("Resumen", template.FontSize(13), template.Bold())
				col.Spacer(document.Mm(2))
			})
		})
		for _, item := range table.summary {
			page.AutoRow(func(row *template.RowBuilder) {
				row.Col(8, func(col *template.ColBuilder) {
					col.Text(item.Label, template.FontSize(8))
				})
				row.Col(4, func(col *template.ColBuilder) {
					col.Text(item.Value, template.AlignRight(), template.FontSize(8), template.Bold())
				})
			})
		}
		page.AutoRow(func(row *template.RowBuilder) {
			row.Col(12, func(col *template.ColBuilder) {
				col.Spacer(document.Mm(5))
				col.Text("Detalle", template.FontSize(13), template.Bold())
				col.Spacer(document.Mm(2))
			})
		})
	}

	headers := make([]string, len(table.columns))
	for index, column := range table.columns {
		headers[index] = column.Label
	}
	rows := make([][]string, 0, len(table.rows))
	for _, data := range table.rows {
		cells := make([]string, len(table.columns))
		for index, column := range table.columns {
			cells[index] = pdfValue(data[column.Key], column.Type)
		}
		rows = append(rows, cells)
	}
	page.AutoRow(func(row *template.RowBuilder) {
		row.Col(12, func(col *template.ColBuilder) {
			if len(rows) == 0 {
				col.Text("Sin resultados para los filtros seleccionados.", template.FontSize(9), template.TextColor(pdf.Gray(0.45)))
				return
			}
			widths := make([]float64, len(headers))
			for index := range widths {
				widths[index] = 100 / float64(len(widths))
			}
			grid := template.Border(
				template.BorderWidth(document.Pt(0.4)),
				template.BorderColor(pdf.Gray(0.75)),
			)
			col.Table(headers, rows,
				template.ColumnWidths(widths...),
				template.TableHeaderStyle(template.TextColor(pdf.White), template.BgColor(green)),
				template.TableStripe(soft),
				template.WithTableCellBorder(grid),
			)
		})
	})

	data, err := doc.Generate()
	if err != nil {
		return nil, err
	}
	return data, nil
}

func pdfValue(value any, columnType string) string {
	if value == nil {
		return "—"
	}
	switch columnType {
	case "date", "datetime":
		if parsed, ok := value.(time.Time); ok {
			if columnType == "date" {
				return parsed.Format("02/01/2006")
			}
			return parsed.Format("02/01/2006 15:04")
		}
	case "bytes":
		if number, ok := toInt64(value); ok {
			return formatBytes(number)
		}
	case "int":
		if number, ok := toInt64(value); ok {
			return fmt.Sprintf("%d", number)
		}
	}
	return fmt.Sprint(value)
}
