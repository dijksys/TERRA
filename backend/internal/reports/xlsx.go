package reports

import (
	"fmt"
	"strconv"
	"time"

	"github.com/xuri/excelize/v2"
)

func buildXLSX(id string, table *tableData) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetDocProps(&excelize.DocProperties{
		Title: "TERRA · " + table.title, Subject: "Informe institucional",
		Creator: "TERRA", Description: "Generado por el módulo de reportes de TERRA",
	}); err != nil {
		return nil, err
	}

	const summarySheet = "Resumen"
	if err := f.SetSheetName("Sheet1", summarySheet); err != nil {
		return nil, err
	}
	if _, err := f.NewSheet("Datos"); err != nil {
		return nil, err
	}

	headerStyle, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"047857"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
	})
	if err != nil {
		return nil, err
	}
	titleStyle, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 16, Color: "047857"}})
	if err != nil {
		return nil, err
	}
	dateStyle, err := f.NewStyle(&excelize.Style{CustomNumFmt: strPtr("dd/mm/yyyy")})
	if err != nil {
		return nil, err
	}
	dateTimeStyle, err := f.NewStyle(&excelize.Style{CustomNumFmt: strPtr("dd/mm/yyyy hh:mm")})
	if err != nil {
		return nil, err
	}
	numberStyle, err := f.NewStyle(&excelize.Style{CustomNumFmt: strPtr("#,##0")})
	if err != nil {
		return nil, err
	}

	summaryCells := []struct {
		cell  string
		value string
		style int
	}{
		{"A1", "TERRA · " + table.title, titleStyle},
		{"A2", "Alcance: " + table.scope, 0},
		{"A3", "Periodo: " + table.period, 0},
		{"A4", "Área: " + table.area, 0},
		{"A5", "Generado: " + table.generatedAt.Format("02/01/2006 15:04"), 0},
		{"A7", "Resumen", headerStyle},
		{"A8", "Indicador", headerStyle},
		{"B8", "Valor", headerStyle},
	}
	for _, cell := range summaryCells {
		if err := f.SetCellStr(summarySheet, cell.cell, cell.value); err != nil {
			return nil, err
		}
		if cell.style > 0 {
			if err := f.SetCellStyle(summarySheet, cell.cell, cell.cell, cell.style); err != nil {
				return nil, err
			}
		}
	}
	for index, item := range table.summary {
		row := 9 + index
		if err := f.SetCellStr(summarySheet, "A"+strconv.Itoa(row), item.Label); err != nil {
			return nil, err
		}
		if err := f.SetCellStr(summarySheet, "B"+strconv.Itoa(row), item.Value); err != nil {
			return nil, err
		}
	}
	if err := f.SetColWidth(summarySheet, "A", "A", 46); err != nil {
		return nil, err
	}
	if err := f.SetColWidth(summarySheet, "B", "B", 30); err != nil {
		return nil, err
	}

	const dataSheet = "Datos"
	for index, column := range table.columns {
		cell, err := excelize.CoordinatesToCellName(index+1, 1)
		if err != nil {
			return nil, err
		}
		if err := f.SetCellStr(dataSheet, cell, column.Label); err != nil {
			return nil, err
		}
		width := 18.0
		switch column.Type {
		case "datetime":
			width = 22
		case "bytes", "int":
			width = 14
		}
		colName, err := excelize.ColumnNumberToName(index + 1)
		if err != nil {
			return nil, err
		}
		if err := f.SetColWidth(dataSheet, colName, colName, width); err != nil {
			return nil, err
		}
	}
	lastHeaderCell, err := excelize.CoordinatesToCellName(len(table.columns), 1)
	if err != nil {
		return nil, err
	}
	if err := f.SetCellStyle(dataSheet, "A1", lastHeaderCell, headerStyle); err != nil {
		return nil, err
	}
	if err := f.SetPanes(dataSheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	if len(table.columns) > 0 && table.total > 0 {
		lastDataCell, err := excelize.CoordinatesToCellName(len(table.columns), len(table.rows)+1)
		if err != nil {
			return nil, err
		}
		if err := f.AutoFilter(dataSheet, "A1:"+lastDataCell, []excelize.AutoFilterOptions{}); err != nil {
			return nil, err
		}
	}

	for rowIndex, row := range table.rows {
		rowNumber := rowIndex + 2
		for colIndex, column := range table.columns {
			cell, err := excelize.CoordinatesToCellName(colIndex+1, rowNumber)
			if err != nil {
				return nil, err
			}
			if err := setExcelCell(f, dataSheet, cell, column.Type, row[column.Key], dateStyle, dateTimeStyle, numberStyle); err != nil {
				return nil, err
			}
		}
	}

	f.SetActiveSheet(1)
	buffer, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func setExcelCell(f *excelize.File, sheet, cell, columnType string, value any, dateStyle, dateTimeStyle, numberStyle int) error {
	if value == nil {
		return nil
	}
	switch columnType {
	case "date", "datetime":
		if parsed, ok := value.(time.Time); ok {
			if err := f.SetCellValue(sheet, cell, parsed); err != nil {
				return err
			}
			style := dateTimeStyle
			if columnType == "date" {
				style = dateStyle
			}
			return f.SetCellStyle(sheet, cell, cell, style)
		}
	case "int", "bytes":
		if number, ok := toInt64(value); ok {
			if err := f.SetCellInt(sheet, cell, number); err != nil {
				return err
			}
			return f.SetCellStyle(sheet, cell, cell, numberStyle)
		}
	}
	return f.SetCellStr(sheet, cell, fmt.Sprint(value))
}

func toInt64(value any) (int64, bool) {
	switch number := value.(type) {
	case int:
		return int64(number), true
	case int32:
		return int64(number), true
	case int64:
		return number, true
	case float64:
		return int64(number), true
	}
	return 0, false
}

func strPtr(value string) *string { return &value }
