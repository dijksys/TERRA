// El paquete organization es dueño del catálogo municipal: áreas, cargos y sus
// asignaciones históricas. Los cargos son datos organizativos, nunca roles de seguridad.
package organization

import (
	"time"

	"github.com/google/uuid"
)

type Area struct {
	ID               uuid.UUID `json:"id"`
	Name             string    `json:"name"`
	Slug             string    `json:"slug"`
	Status           string    `json:"status"`
	Responsibilities []string  `json:"responsibilities"`
	PositionCount    int       `json:"position_count"`
	UserCount        int       `json:"user_count"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type Position struct {
	ID               uuid.UUID `json:"id"`
	AreaID           uuid.UUID `json:"area_id"`
	Name             string    `json:"name"`
	Slug             string    `json:"slug"`
	NormalizedName   string    `json:"-"`
	Status           string    `json:"status"`
	Responsibilities []string  `json:"responsibilities"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}
