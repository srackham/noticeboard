package admintable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/ships"
)

// Ships maps the ship schedule cache to the Table contract.
type Ships struct {
	db *sql.DB
}

// NewShips returns the ships adapter for db.
func NewShips(db *sql.DB) *Ships {
	return &Ships{db: db}
}

// Slug is the URL segment and registry key.
func (t *Ships) Slug() string { return "ships" }

// Title is the page heading.
func (t *Ships) Title() string { return "Ships" }

// Columns are the table's columns, in schema order.
func (t *Ships) Columns() []string {
	return []string{
		"id", "updated_at", "ship_name", "imo", "arrives_at", "departs_at",
		"berth", "agent", "cargo", "last_port", "next_port",
	}
}

// Fields are the editable columns: every column except the ID.
func (t *Ships) Fields() []Field {
	return []Field{
		{Name: "updated_at", Label: "Updated at (date and time, or now)", Hint: "updated_at"},
		{Name: "ship_name", Label: "Ship name", Hint: "ship_name"},
		{Name: "imo", Label: "IMO", Hint: "imo", Optional: true},
		{Name: "arrives_at", Label: "Arrives at (date and time, or blank)", Hint: "arrives_at", Optional: true},
		{Name: "departs_at", Label: "Departs at (date and time, or blank)", Hint: "departs_at", Optional: true},
		{Name: "berth", Label: "Berth", Hint: "berth", Optional: true},
		{Name: "agent", Label: "Agent", Hint: "agent", Optional: true},
		{Name: "cargo", Label: "Cargo", Hint: "cargo", Optional: true},
		{Name: "last_port", Label: "Last port", Hint: "last_port", Optional: true},
		{Name: "next_port", Label: "Next port", Hint: "next_port", Optional: true},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Ships) DefaultOrder() Order {
	return Order{Column: "arrives_at"}
}

// Defaults returns a new record's values.
func (t *Ships) Defaults(ctx context.Context) (Values, error) {
	loc, err := storedZone(ctx, t.db)
	if err != nil {
		return nil, err
	}
	return Values{
		"updated_at": localtime.FormatIn(time.Now(), loc),
	}, nil
}

// List returns one page of ships with their raw column values, in the given
// order.
func (t *Ships) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := ships.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Ships))
	for i, s := range p.Ships {
		rows[i] = Row{
			ID: s.ID,
			Cells: []string{
				strconv.FormatInt(s.ID, 10),
				s.UpdatedAt,
				s.ShipName,
				s.IMO,
				s.ArrivesAt,
				s.DepartsAt,
				s.Berth,
				s.Agent,
				s.Cargo,
				s.LastPort,
				s.NextPort,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a ship.
func (t *Ships) Load(ctx context.Context, id int64) (Values, error) {
	s, err := ships.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapShipsError(err)
	}
	return Values{
		"updated_at": s.UpdatedAt,
		"ship_name":  s.ShipName,
		"imo":        s.IMO,
		"arrives_at": s.ArrivesAt,
		"departs_at": s.DepartsAt,
		"berth":      s.Berth,
		"agent":      s.Agent,
		"cargo":      s.Cargo,
		"last_port":  s.LastPort,
		"next_port":  s.NextPort,
	}, nil
}

// Create adds a ship.
func (t *Ships) Create(ctx context.Context, v Values) error {
	return mapShipsError(ships.Create(ctx, t.db, parseShipsValues(v)))
}

// Update changes a ship's editable values.
func (t *Ships) Update(ctx context.Context, id int64, v Values) error {
	return mapShipsError(ships.Update(ctx, t.db, id, parseShipsValues(v)))
}

// Delete removes a ship.
func (t *Ships) Delete(ctx context.Context, id int64) error {
	return mapShipsError(ships.Delete(ctx, t.db, id))
}

// parseShipsValues converts the form's text values. The repository checks the
// timestamps and the ship name.
func parseShipsValues(v Values) ships.Values {
	trim := func(name string) string { return strings.TrimSpace(v[name]) }
	return ships.Values{
		UpdatedAt: trim("updated_at"),
		ShipName:  trim("ship_name"),
		IMO:       trim("imo"),
		ArrivesAt: trim("arrives_at"),
		DepartsAt: trim("departs_at"),
		Berth:     trim("berth"),
		Agent:     trim("agent"),
		Cargo:     trim("cargo"),
		LastPort:  trim("last_port"),
		NextPort:  trim("next_port"),
	}
}

// mapShipsError converts a repository error to the contract's error types.
func mapShipsError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs ships.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, ships.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("ships table: %w", err)
}
