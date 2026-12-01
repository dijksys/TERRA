package reports

import (
	"fmt"
	"time"

	"github.com/xuri/excelize/v2"
)

func buildXLSX(id string, table *tableData) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetDocProps(&excelize.DocProperties{
		Title: "TERRA · " + table.title, Subject: "Informe institucional",
		Creator: "TERRA", Description: "Generado por el módulo de reportes de TERRA",
	})

	const summarySheet = "Resumen"
	_ = f.SetSheetName("Sheet1", summarySheet)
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

	_ = f.SetCellStr(summarySheet, "A1", "TERRA · "+table.title)
	_ = f.SetCellStyle(summarySheet, "A1", "A1", titleStyle)
	_ = f.SetCellStr(summarySheet, "A2", "Alcance: "+table.scope)
	_ = f.SetCellStr(summarySheet, "A3", "Periodo: "+table.period)
	_ = f.SetCellStr(summarySheet, "A4", "Área: "+table.area)
	_ = f.SetCellStr(summarySheet, "A5", "Generado: "+time.Now().Format("02/01/2006 15:04"))
	_ = f.SetCellStr(summarySheet, "A7", "Resumen")
	_ = f.SetCellStyle(summarySheet, "A7", "A7", headerStyle)
	_ = f.SetCellStr(summarySheet, "A8", "Indicador")
	_ = f.SetCellStr(summarySheet, "B8", "Valor")
	_ = f.SetCellStyle(summarySheet, "A8", "B8", headerStyle)
	for index, item := range table.summary {
		row := 9 + index
		_ = f.SetCellStr(summarySheet, fmt.Sprintf("A%d", row), item.Label)
		_ = f.SetCellStr(summarySheet, fmt.Sprintf("B%d", row), item.Value)
	}
	_ = f.SetColWidth(summarySheet, "A", "A", 46)
	_ = f.SetColWidth(summarySheet, "B", "B", 30)

	const dataSheet = "Datos"
	for index, column := range table.columns {
		cell, _ := excelize.CoordinatesToCellName(index+1, 1)
		_ = f.SetCellStr(dataSheet, cell, column.Label)
		width := 18.0
		switch column.Type {
		case "datetime":
			width = 22
		case "bytes", "int":
			width = 14
		}
		colName, _ := excelize.ColumnNumberToName(index + 1)
		_ = f.SetColWidth(dataSheet, colName, colName, width)
	}
	lastCell, _ := excelize.CoordinatesToCellName(len(table.columns), 1)
	_ = f.SetCellStyle(dataSheet, "A1", lastCell, headerStyle)
	_ = f.SetPanes(dataSheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	if len(table.columns) > 0 && table.total > 0 {
		_ = f.AutoFilter(dataSheet, "A1:"+lastCell, []excelize.AutoFilterOptions{})
	}

	for rowIndex, row := range table.rows {
		rowNumber := rowIndex + 2
		for colIndex, column := range table.columns {
			cell, _ := excelize.CoordinatesToCellName(colIndex+1, rowNumber)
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
