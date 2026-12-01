// El paquete reports expone el catálogo institucional de informes administrativos.
// Las consultas viven en el repositorio, el alcance se resuelve en el servicio y
// los handlers solo traducen HTTP.
package reports

import (
	"time"

	"github.com/google/uuid"
)

const (
	ReportWorkers          = "workers"
	ReportDownloads        = "downloads"
	ReportDriveConnections = "drive_connections"
	ReportAudit            = "audit"
	ReportOrganization     = "organization"
	MaxExportRows          = 20000
	ScopeInstitutional     = "institutional"
	ScopeOperational       = "operational"
)

type Report struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	UsesPeriod  bool     `json:"uses_period"`
	PeriodField string   `json:"period_field,omitempty"`
	Statuses    []string `json:"statuses,omitempty"`
	Scope       string   `json:"scope"`
}

type AreaOption struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}

type Catalog struct {
	Reports []Report     `json:"data"`
	Areas   []AreaOption `json:"areas"`
}

type Filter struct {
	AreaID     *uuid.UUID
	PositionID *uuid.UUID
	Status     string
	Action     string
	From       *time.Time
	To         *time.Time // límite superior exclusivo
	Page       int
	Size       int
}

type Column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Type  string `json:"type"`
}

type Summary struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type Page struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}

type Result struct {
	Report      string           `json:"report"`
	Title       string           `json:"title"`
	Scope       string           `json:"scope"`
	PeriodLabel string           `json:"period_label"`
	AreaLabel   string           `json:"area_label"`
	Columns     []Column         `json:"columns"`
	Rows        []map[string]any `json:"data"`
	Summary     []Summary        `json:"summary"`
	Pagination  Page             `json:"pagination"`
}

type ExportFile struct {
	Name        string
	ContentType string
	Data        []byte
	Records     int
}

type tableData struct {
	title       string
	scope       string
	columns     []Column
	rows        []map[string]any
	total       int
	summary     []Summary
	period      string
	area        string
	generatedAt time.Time
}
