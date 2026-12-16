package mandado

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"modulo/kit/sale"
)

// Courier is a delivery person, known by the SALE QR they open Mandado on, with how their day goes.
type Courier struct {
	PointID uuid.UUID `json:"point_id"`
	Name    string    `json:"name"`
	// Open are orders still to deliver or to get paid.
	Open      int `json:"open"`
	Delivered int `json:"delivered"`
	// PaidCents is what SALE proved paid today; CashCents what was closed outside SALE today. Order totals, not test amounts.
	PaidCents int64 `json:"paid_cents"`
	CashCents int64 `json:"cash_cents"`
}

// SawCourier records the QR a team screen opened on, so the owner can send orders to it. Its name follows SALE's.
func (s *Service) SawCourier(ctx context.Context, install uuid.UUID, point sale.Point) error {
	name := strings.TrimSpace(point.Name)
	if name == "" {
		name = "Repartidor"
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO couriers (install_id, point_id, name) VALUES ($1, $2, $3)
		ON CONFLICT (install_id, point_id) DO UPDATE SET name = excluded.name WHERE couriers.name IS DISTINCT FROM excluded.name`,
		install, point.ID, name); err != nil {
		return fmt.Errorf("record courier: %w", err)
	}
	return nil
}

// Couriers are the store's delivery people with today's numbers, store time.
func (s *Service) Couriers(ctx context.Context, install uuid.UUID) ([]Courier, error) {
	rows, err := s.db.Query(ctx, `
		SELECT c.point_id, c.name,
			count(o.id) FILTER (WHERE `+stillOpen+`)::int,
			count(o.id) FILTER (WHERE o.cancelled_at IS NULL AND `+sameDay("o.delivered_at")+`)::int,
			coalesce(sum(o.total_cents) FILTER (WHERE `+sameDay("o.paid_at")+`), 0)::bigint,
			coalesce(sum(o.total_cents) FILTER (WHERE o.paid_at IS NULL AND `+sameDay("o.closed_outside_at")+`), 0)::bigint
		FROM couriers c LEFT JOIN orders o ON o.install_id = c.install_id AND o.point_id = c.point_id
		WHERE c.install_id = $1
		GROUP BY c.point_id, c.name ORDER BY lower(c.name), c.point_id`, install)
	if err != nil {
		return nil, fmt.Errorf("read couriers: %w", err)
	}
	couriers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Courier])
	if err != nil {
		return nil, fmt.Errorf("read couriers: %w", err)
	}
	return couriers, nil
}
