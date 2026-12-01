package reports

import (
	"archive/zip"
	"bytes"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func testTable(rows int) *tableData {
	location, _ := time.LoadLocation("America/Lima")
	data := make([]map[string]any, 0, rows)
	for index := 0; index < rows; index++ {
		data = append(data, map[string]any{
			"name":       "María Fernanda Rodríguez · áéíóú ñÑ ¿¡ =1+1",
			"created_at": time.Date(2026, 12, 1, 8, 30, 0, 0, location),
			"count":      int64(index + 1),
			"notes":      "",
		})
	}
	return &tableData{
		title: "Trabajadores", scope: "institutional", period: "01/12/2026 – 01/12/2026",
		area: "Recursos Humanos", generatedAt: time.Date(2026, 12, 1, 9, 15, 0, 0, location),
		columns: []Column{
			{Key: "name", Label: "Trabajador", Type: "text"},
			{Key: "created_at", Label: "Registro", Type: "date"},
			{Key: "count", Label: "Cantidad", Type: "int"},
			{Key: "notes", Label: "Notas", Type: "text"},
		},
		rows: data, total: rows,
		summary: []Summary{{Label: "Trabajadores", Value: "2"}},
	}
}

func TestBuildXLSXPreservesSheetsDataFormatsAndFilter(t *testing.T) {
	data, err := buildXLSX("workers", testTable(2))
	if err != nil {
		t.Fatal(err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sheets := file.GetSheetList()
	if len(sheets) != 2 || sheets[0] != "Resumen" || sheets[1] != "Datos" {
		t.Fatalf("hojas=%v", sheets)
	}
	rows, err := file.GetRows("Datos")
	if err != nil || len(rows) != 3 {
		t.Fatalf("filas=%d err=%v", len(rows), err)
	}
	if !strings.Contains(rows[1][0], "áéíóú ñÑ ¿¡") || !strings.Contains(rows[1][0], "=1+1") {
		t.Fatalf("texto español o fórmula escapada: %v", rows[1][0])
	}
	if formula, _ := file.GetCellFormula("Datos", "A2"); formula != "" {
		t.Fatalf("valor de usuario interpretado como fórmula: %s", formula)
	}
	styleID, err := file.GetCellStyle("Datos", "B2")
	if err != nil {
		t.Fatal(err)
	}
	style, err := file.GetStyle(styleID)
	if err != nil || style.CustomNumFmt == nil || *style.CustomNumFmt != "dd/mm/yyyy" {
		t.Fatalf("formato de fecha: %+v err=%v", style, err)
	}
	if cellType, _ := file.GetCellType("Datos", "C2"); cellType != excelize.CellTypeNumber && cellType != excelize.CellTypeUnset {
		t.Fatalf("tipo numérico=%v", cellType)
	}
	if !xmlContains(data, regexp.MustCompile(`<autoFilter[^>]*ref="[^"]*\$D\$3"`)) {
		found := xmlFind(data, regexp.MustCompile(`<autoFilter[^>]*>`))
		t.Fatalf("el autofiltro no abarca todas las filas: %s", found)
	}
}

func xmlFind(data []byte, pattern *regexp.Regexp) string {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}
	for _, entry := range reader.File {
		if !strings.HasPrefix(entry.Name, "xl/worksheets/") || !strings.HasSuffix(entry.Name, ".xml") {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			continue
		}
		content, _ := io.ReadAll(file)
		_ = file.Close()
		if match := pattern.Find(content); match != nil {
			return string(match)
		}
	}
	return ""
}

func xmlContains(data []byte, pattern *regexp.Regexp) bool {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, entry := range reader.File {
		if !strings.HasPrefix(entry.Name, "xl/worksheets/") || !strings.HasSuffix(entry.Name, ".xml") {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			continue
		}
		content, _ := io.ReadAll(file)
		_ = file.Close()
		if pattern.Match(content) {
			return true
		}
	}
	return false
}

func TestBuildPDFSupportsSpanishAndMultiplePages(t *testing.T) {
	table := testTable(90)
	data, err := buildPDFDocument(table, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Fatal("el PDF no tiene cabecera")
	}
	text := string(data)
	for _, expected := range [][]byte{
		[]byte("\xc1rea"), []byte("Mar\xeda"), []byte("\xf1\xd1"), []byte("\xbf\xa1"),
	} {
		if !bytes.Contains(data, expected) {
			t.Fatalf("el PDF no contiene el carácter WinAnsi %q", expected)
		}
	}
	if strings.Count(text, "/Type /Page") < 3 {
		t.Fatalf("el PDF no contiene varias páginas: %d", strings.Count(text, "/Type /Page"))
	}
	if !strings.Contains(text, "Resumen") || !strings.Contains(text, "Detalle") {
		t.Fatal("el PDF no contiene las secciones del informe")
	}
}

func BenchmarkBuildXLSXMaxRows(b *testing.B) {
	table := testTable(MaxExportRows)
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := buildXLSX("workers", table); err != nil {
			b.Fatal(err)
		}
	}
}
