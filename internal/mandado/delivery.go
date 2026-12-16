package mandado

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"modulo/kit/sale"
)

// PaymentClosedOutside is the event of a charge the store closed as "Cobrado fuera de SALE". The kit has no constant for it.
const PaymentClosedOutside = "payment.closed_outside"

// Step is what a delivery person says happened to an order.
type Step string

const (
	LeftStore Step = "salir"
	Delivered Step = "entregar"
	// NotReceived sends the order back to the store, to go out again or be cancelled by the owner.
	NotReceived Step = "regresar"
)

var steps = map[Step]string{
	LeftStore: `UPDATE orders o SET out_at = now(), out_by = $4, returned_at = NULL, returned_by = NULL
		WHERE o.install_id = $1 AND o.id = $2 AND o.point_id = $3 AND o.cancelled_at IS NULL AND o.delivered_at IS NULL`,
	Delivered: `UPDATE orders o SET delivered_at = now(), delivered_by = $4, out_at = coalesce(o.out_at, now()),
			out_by = coalesce(o.out_by, $4), returned_at = NULL, returned_by = NULL
		WHERE o.install_id = $1 AND o.id = $2 AND o.point_id = $3 AND o.cancelled_at IS NULL AND o.delivered_at IS NULL`,
	NotReceived: `UPDATE orders o SET returned_at = now(), returned_by = $4, out_at = NULL, out_by = NULL
		WHERE o.install_id = $1 AND o.id = $2 AND o.point_id = $3 AND o.cancelled_at IS NULL AND o.delivered_at IS NULL`,
}

// Advance records a step on one of the delivery person's own orders, with who did it.
func (s *Service) Advance(ctx context.Context, team sale.Team, id uuid.UUID, step Step) error {
	sql, ok := steps[step]
	if !ok {
		return ErrNotFound
	}
	err := s.change(ctx, team.InstallID, id, sql, team.Point.ID, team.Member.ID)
	if !errors.Is(err, ErrClosed) {
		return err
	}
	// Another delivery person's order must look like it doesn't exist.
	mine, findErr := s.isCouriers(ctx, team, id)
	switch {
	case findErr != nil:
		return findErr
	case !mine:
		return ErrNotFound
	}
	return err
}

func (s *Service) isCouriers(ctx context.Context, team sale.Team, id uuid.UUID) (mine bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE install_id = $1 AND id = $2 AND point_id = $3)`,
		team.InstallID, id, team.Point.ID).Scan(&mine)
	if err != nil {
		return false, fmt.Errorf("find order: %w", err)
	}
	return mine, nil
}

// Charge proposes the saved total of one of the delivery person's own orders. SALE Cobros then shows the QR, sends it or gives a link.
func (s *Service) Charge(ctx context.Context, team sale.Team, pass string, id uuid.UUID) (proposalID string, err error) {
	var folio int
	var total int64
	var cancelled, paid bool
	err = s.db.QueryRow(ctx, `
		SELECT folio, total_cents, cancelled_at IS NOT NULL, paid_at IS NOT NULL OR closed_outside_at IS NOT NULL
		FROM orders WHERE install_id = $1 AND id = $2 AND point_id = $3`,
		team.InstallID, id, team.Point.ID).Scan(&folio, &total, &cancelled, &paid)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", ErrNotFound
	case err != nil:
		return "", fmt.Errorf("read order: %w", err)
	case cancelled:
		return "", ErrClosed
	case paid:
		return "", ErrAlreadyPaid
	}
	return s.sale.ProposeFrom(ctx, sale.TeamScreen, sale.Proposal{
		SessionToken: pass, InstallID: team.InstallID, AmountCents: total,
		Concept: fmt.Sprintf("Pedido %d a domicilio", folio), Metadata: map[string]string{"order_id": id.String()},
	})
}

// MarkPaid records the payment on the order that proposed it. A cancelled order comes back: it was paid, so it gets
// delivered or the money returned. A second paid proposal is counted, so the owner returns it.
func MarkPaid(ctx context.Context, tx pgx.Tx, paid sale.Payment) error {
	id, err := uuid.Parse(paid.Metadata["order_id"])
	if err != nil {
		return nil
	}
	// Paid after the store closed it as cash: one of the two goes back.
	tag, err := tx.Exec(ctx, `UPDATE orders SET payment_id = $3, paid_at = $4, cancelled_at = NULL, pending_payment = false,
			extra_payments = extra_payments + (closed_outside_at IS NOT NULL)::int
		WHERE id = $1 AND install_id = $2 AND paid_at IS NULL`,
		id, paid.InstallID, paid.PaymentID, paid.PaidAt)
	if err != nil {
		return fmt.Errorf("record payment: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET extra_payments = extra_payments + 1 WHERE id = $1 AND install_id = $2 AND payment_id <> $3`,
		id, paid.InstallID, paid.PaymentID); err != nil {
		return fmt.Errorf("record extra payment: %w", err)
	}
	return nil
}

// MarkClosedOutside records cash: the store says it was paid another way. It never overrides a payment SALE proved.
func MarkClosedOutside(ctx context.Context, tx pgx.Tx, closed sale.Payment) error {
	id, err := uuid.Parse(closed.Metadata["order_id"])
	if err != nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET closed_outside_at = $3, cancelled_at = NULL
		WHERE id = $1 AND install_id = $2 AND NOT pending_payment AND paid_at IS NULL AND closed_outside_at IS NULL`,
		id, closed.InstallID, closed.PaidAt); err != nil {
		return fmt.Errorf("record payment outside SALE: %w", err)
	}
	return nil
}
