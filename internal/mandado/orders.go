package mandado

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Line is one product of an order, priced by the owner.
type Line struct {
	Name      string `json:"name"`
	Quantity  int64  `json:"quantity"`
	UnitCents int64  `json:"unit_cents"`
}

// NewOrder is what the owner types. The total is always computed here.
type NewOrder struct {
	// ID comes from the form, so sending the same order twice after a lost answer saves it once.
	ID            uuid.UUID `json:"id"`
	PointID       uuid.UUID `json:"point_id"`
	Recipient     string    `json:"recipient"`
	Address       string    `json:"address"`
	Reference     string    `json:"reference"`
	Note          string    `json:"note"`
	Lines         []Line    `json:"lines"`
	DeliveryCents int64     `json:"delivery_cents"`
}

// Order is how both screens see an order.
type Order struct {
	Lat           *float64   `json:"lat,omitempty"`
	Lng           *float64   `json:"lng,omitempty"`
	UberAt        *time.Time `json:"uber_at,omitempty"`
	Origin        string     `json:"origin"`
	ID            uuid.UUID  `json:"id"`
	Folio         int        `json:"folio"`
	PointID       uuid.UUID  `json:"point_id"`
	Courier       string     `json:"courier"`
	Recipient     string     `json:"recipient"`
	Address       string     `json:"address"`
	Reference     string     `json:"reference"`
	Note          string     `json:"note"`
	Lines         []Line     `json:"lines"`
	DeliveryCents int64      `json:"delivery_cents"`
	TotalCents    int64      `json:"total_cents"`
	CreatedAt     time.Time  `json:"created_at"`
	OutAt         *time.Time `json:"out_at"`
	DeliveredAt   *time.Time `json:"delivered_at"`
	// Status is pending, out, returned, delivered or cancelled.
	Status string `json:"status"`
	// Payment is paid (proved by SALE), cash (closed outside SALE) or none.
	Payment string `json:"payment"`
	// ExtraPayments are other proposals for this order that were also paid: the store returns them.
	ExtraPayments int `json:"extra_payments"`
	// Open means someone still has to deliver it or get it paid.
	Open      bool `json:"open"`
	Forgotten bool `json:"forgotten"`
}

func (o *NewOrder) normalize() (totalCents int64, err error) {
	o.Recipient, o.Address = strings.TrimSpace(o.Recipient), strings.TrimSpace(o.Address)
	o.Reference, o.Note = strings.TrimSpace(o.Reference), strings.TrimSpace(o.Note)
	if o.Address == "" || !fits(o.Recipient, maxRecipientLen) || !fits(o.Address, maxAddressLen) ||
		!fits(o.Reference, maxReferenceLen) || !fits(o.Note, maxNoteLen) {
		return 0, ErrInvalidOrder
	}
	if len(o.Lines) == 0 || len(o.Lines) > maxLines || o.DeliveryCents < 0 || o.DeliveryCents > maxTotalCents {
		return 0, ErrInvalidOrder
	}
	totalCents = o.DeliveryCents
	for i := range o.Lines {
		line := &o.Lines[i]
		line.Name = strings.TrimSpace(line.Name)
		if line.Name == "" || !fits(line.Name, maxNameLen) || line.Quantity < 1 || line.Quantity > maxQuantity ||
			line.UnitCents < 0 || line.UnitCents > maxUnitCents {
			return 0, ErrInvalidOrder
		}
		totalCents += line.Quantity * line.UnitCents
	}
	if totalCents < 1 || totalCents > maxTotalCents {
		return 0, ErrInvalidOrder
	}
	return totalCents, nil
}

// fits also refuses NUL, which PostgreSQL can't store in text.
func fits(text string, limit int) bool {
	return utf8.RuneCountInString(text) <= limit && !strings.ContainsRune(text, 0)
}

// Create saves an order for one of the store's delivery people, with the next folio of that store.
func (s *Service) Create(ctx context.Context, install uuid.UUID, order NewOrder) (Order, error) {
	total, err := order.normalize()
	if err != nil {
		return Order{}, err
	}
	lines, err := json.Marshal(order.Lines)
	if err != nil {
		return Order{}, fmt.Errorf("encode lines: %w", err)
	}
	if order.ID == uuid.Nil {
		order.ID = uuid.New()
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if known, err := isCourier(ctx, tx, install, order.PointID); err != nil || !known {
			return errors.Join(err, errIf(!known, ErrUnknownCourier))
		}
		// Two orders at once must not get the same folio.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, install); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO orders (id, install_id, folio, point_id, recipient, address, reference, note, lines, delivery_cents, total_cents)
			SELECT $1, $2, coalesce(max(folio), 0) + 1, $3, $4, $5, $6, $7, $8, $9, $10 FROM orders WHERE install_id = $2
			ON CONFLICT (id) DO NOTHING`,
			order.ID, install, order.PointID, order.Recipient, order.Address, order.Reference, order.Note, lines, order.DeliveryCents, total)
		return err
	})
	if errors.Is(err, ErrUnknownCourier) {
		return Order{}, err
	}
	if err != nil {
		return Order{}, fmt.Errorf("save order: %w", err)
	}
	return s.find(ctx, install, order.ID)
}

func errIf(cond bool, err error) error {
	if cond {
		return err
	}
	return nil
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func isCourier(ctx context.Context, db querier, install, point uuid.UUID) (known bool, err error) {
	err = db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM couriers WHERE install_id = $1 AND point_id = $2)`, install, point).Scan(&known)
	if err != nil {
		return false, fmt.Errorf("find courier: %w", err)
	}
	return known, nil
}

// stillOpen is an order that needs someone: not cancelled, and either not delivered or not paid yet.
const stillOpen = `(o.cancelled_at IS NULL AND (o.delivered_at IS NULL OR (o.paid_at IS NULL AND o.closed_outside_at IS NULL)))`

var closedToday = sameDay(`coalesce(o.delivered_at, o.cancelled_at)`)

// owesBack is money the store has to return; the owner keeps seeing it until the order is forgotten.
const owesBack = `(o.forgotten_at IS NULL AND (o.extra_payments > 0 OR (o.cancelled_at IS NOT NULL AND o.paid_at IS NOT NULL)))`

var orderColumns = `
	o.id, o.folio, coalesce(o.point_id, '00000000-0000-0000-0000-000000000000'), coalesce(c.name, ''), o.recipient, o.address, o.reference, o.note, o.lines,
	o.delivery_cents, o.total_cents, o.created_at, o.out_at, o.delivered_at,
	CASE WHEN o.cancelled_at IS NOT NULL THEN 'cancelled' WHEN o.delivered_at IS NOT NULL THEN 'delivered'
		WHEN o.returned_at IS NOT NULL THEN 'returned' WHEN o.out_at IS NOT NULL THEN 'out' ELSE 'pending' END,
	CASE WHEN o.paid_at IS NOT NULL THEN 'paid' WHEN o.closed_outside_at IS NOT NULL THEN 'cash' ELSE 'none' END,
	o.extra_payments, ` + stillOpen + `, o.forgotten_at IS NOT NULL, o.lat, o.lng, o.uber_at, o.origin
	FROM orders o LEFT JOIN couriers c ON c.install_id = o.install_id AND c.point_id = o.point_id`

func (s *Service) query(ctx context.Context, sql string, args ...any) ([]Order, error) {
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("read orders: %w", err)
	}
	defer rows.Close()
	orders := []Order{}
	for rows.Next() {
		var o Order
		var lines []byte
		if err := rows.Scan(&o.ID, &o.Folio, &o.PointID, &o.Courier, &o.Recipient, &o.Address, &o.Reference, &o.Note, &lines,
			&o.DeliveryCents, &o.TotalCents, &o.CreatedAt, &o.OutAt, &o.DeliveredAt, &o.Status, &o.Payment,
			&o.ExtraPayments, &o.Open, &o.Forgotten, &o.Lat, &o.Lng, &o.UberAt, &o.Origin); err != nil {
			return nil, fmt.Errorf("read orders: %w", err)
		}
		if err := json.Unmarshal(lines, &o.Lines); err != nil {
			return nil, fmt.Errorf("read order lines: %w", err)
		}
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read orders: %w", err)
	}
	return orders, nil
}

func (s *Service) find(ctx context.Context, install, id uuid.UUID) (Order, error) {
	orders, err := s.query(ctx, `SELECT `+orderColumns+` WHERE o.install_id = $1 AND o.id = $2 AND NOT o.pending_payment`, install, id)
	if err != nil {
		return Order{}, err
	}
	if len(orders) == 0 {
		return Order{}, ErrNotFound
	}
	return orders[0], nil
}

// StoreOrders are the store's open orders plus the ones closed today, newest first.
func (s *Service) StoreOrders(ctx context.Context, install uuid.UUID) ([]Order, error) {
	return s.query(ctx, `SELECT `+orderColumns+` WHERE o.install_id = $1 AND NOT o.pending_payment AND (`+stillOpen+` OR `+closedToday+` OR `+owesBack+`)
		ORDER BY o.folio DESC`, install)
}

// CourierOrders are the same, only for one delivery person, oldest first: the order they go out.
func (s *Service) CourierOrders(ctx context.Context, install, point uuid.UUID) ([]Order, error) {
	return s.query(ctx, `SELECT `+orderColumns+` WHERE o.install_id = $1 AND o.point_id = $2 AND (`+stillOpen+` OR `+closedToday+`)
		ORDER BY o.folio`, install, point)
}

// Suggestion is a product the store sent lately, with the last price it had.
type Suggestion struct {
	Name      string `json:"name"`
	UnitCents int64  `json:"unit_cents"`
}

// Suggestions prefill the owner's form: the catalog first, then what the store sent lately. The fee is the store's, or the last one.
func (s *Service) Suggestions(ctx context.Context, install uuid.UUID) (products []Suggestion, deliveryCents int64, err error) {
	rows, err := s.db.Query(ctx, `
		SELECT name, unit_cents FROM (
			SELECT DISTINCT ON (lower(name)) name, unit_cents FROM (
				SELECT name, unit_cents, 0 AS rank, now() AS at FROM products WHERE install_id = $1
				UNION ALL
				SELECT l->>'name', (l->>'unit_cents')::bigint, 1, o.created_at
				FROM orders o, jsonb_array_elements(o.lines) l
				WHERE o.install_id = $1 AND NOT o.pending_payment AND o.created_at > now() - make_interval(days => $2)) every
			ORDER BY lower(name), rank, at DESC) latest
		ORDER BY lower(name) LIMIT 500`, install, suggestFromDays)
	if err != nil {
		return nil, 0, fmt.Errorf("read products: %w", err)
	}
	products, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Suggestion])
	if err != nil {
		return nil, 0, fmt.Errorf("read products: %w", err)
	}
	err = s.db.QueryRow(ctx, `SELECT coalesce(
			(SELECT delivery_cents FROM stores WHERE install_id = $1),
			(SELECT delivery_cents FROM orders WHERE install_id = $1 AND NOT pending_payment ORDER BY created_at DESC LIMIT 1), 0)`, install).Scan(&deliveryCents)
	if err != nil {
		return nil, 0, fmt.Errorf("read delivery fee: %w", err)
	}
	return products, deliveryCents, nil
}

// Reassign sends an order that hasn't been delivered with another delivery person, back to "por salir". A paid one too:
// it may have been paid by link before leaving.
func (s *Service) Reassign(ctx context.Context, install, id, point uuid.UUID) error {
	if known, err := isCourier(ctx, s.db, install, point); err != nil || !known {
		return errors.Join(err, errIf(!known, ErrUnknownCourier))
	}
	return s.change(ctx, install, id, `
		UPDATE orders o SET point_id = $3, out_at = NULL, out_by = NULL, returned_at = NULL, returned_by = NULL
		WHERE o.install_id = $1 AND o.id = $2 AND NOT o.pending_payment AND o.uber_at IS NULL AND o.cancelled_at IS NULL AND o.delivered_at IS NULL`, point)
}

// Cancel closes an order unless it was already delivered and paid. A paid one shows as cancelled and paid: the store returns the money.
func (s *Service) Cancel(ctx context.Context, install, id uuid.UUID) error {
	return s.change(ctx, install, id, `
		UPDATE orders o SET cancelled_at = now()
		WHERE o.install_id = $1 AND o.id = $2 AND NOT o.pending_payment AND o.cancelled_at IS NULL
			AND NOT (o.delivered_at IS NOT NULL AND (o.paid_at IS NOT NULL OR o.closed_outside_at IS NOT NULL))`)
}

// change runs an update guarded by its WHERE and tells apart an order that doesn't exist from one that can't change.
func (s *Service) change(ctx context.Context, install, id uuid.UUID, sql string, args ...any) error {
	tag, err := s.db.Exec(ctx, sql, append([]any{install, id}, args...)...)
	if err != nil {
		return fmt.Errorf("change order: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE install_id = $1 AND id = $2 AND NOT pending_payment)`, install, id).Scan(&exists); err != nil {
		return fmt.Errorf("find order: %w", err)
	}
	if !exists {
		return ErrNotFound
	}
	return ErrClosed
}

// Forget blanks the personal data of orders closed more than ForgetAfterDays ago. Lines and amounts stay; open orders keep it.
func (s *Service) Forget(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `
		UPDATE orders o SET recipient = '', address = '', reference = '', note = '', lat = NULL, lng = NULL, forgotten_at = now()
		WHERE o.forgotten_at IS NULL AND coalesce(o.delivered_at, o.cancelled_at) < now() - make_interval(days => $1)
			AND NOT `+stillOpen, ForgetAfterDays)
	if err != nil {
		return fmt.Errorf("forget old addresses: %w", err)
	}
	return nil
}
