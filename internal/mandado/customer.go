package mandado

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"modulo/kit/sale"
)

type customerOrder struct {
	ID              uuid.UUID `json:"id"`
	AcceptedPrivacy bool      `json:"accepted_privacy"`
	Lat             *float64  `json:"lat"`
	Lng             *float64  `json:"lng"`
	Address         string    `json:"address"`
	Reference       string    `json:"reference"`
	Recipient       string    `json:"recipient"`
	Lines           []struct {
		ProductID uuid.UUID `json:"product_id"`
		Quantity  int64     `json:"quantity"`
	} `json:"lines"`
}

type outsideZone int

func (zone outsideZone) Error() string {
	return "Fuera de la zona de entrega: entregamos hasta " + strconv.FormatFloat(float64(zone)/1000, 'f', -1, 64) + " km."
}

var errUnavailable = errors.New("unavailable product")

func distanceMeters(lat1, lng1, lat2, lng2 float64) float64 {
	const rad = math.Pi / 180
	a := math.Pow(math.Sin((lat2-lat1)*rad/2), 2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Pow(math.Sin((lng2-lng1)*rad/2), 2)
	return 2 * 6_371_000 * math.Asin(math.Sqrt(min(1, a)))
}

func (s *Service) customerStore(w http.ResponseWriter, r *http.Request, customer sale.Customer) {
	store, err := s.StoreOf(r.Context(), customer.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	products, err := s.Products(r.Context(), customer.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	products = slices.DeleteFunc(products, func(p Product) bool { return !p.Available })
	sale.Reply(w, http.StatusOK, map[string]any{
		"store": store, "products": products, "map_configured": s.maps.ticket(customer.InstallID, time.Now()) != "",
	})
}

func (s *Service) customerTicket(w http.ResponseWriter, _ *http.Request, customer sale.Customer) {
	sale.Reply(w, http.StatusOK, map[string]string{"ticket": s.maps.ticket(customer.InstallID, time.Now())})
}

func (s *Service) orderFromCustomer(w http.ResponseWriter, r *http.Request, customer sale.Customer) {
	var in customerOrder
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	if !in.AcceptedPrivacy {
		sale.ReplyError(w, http.StatusBadRequest, "Acepta el aviso de privacidad para continuar.")
		return
	}
	id, err := s.proposeCustomerOrder(r.Context(), customer, sale.Pass(r), in)
	var zone outsideZone
	switch {
	case errors.As(err, &zone):
		sale.ReplyError(w, http.StatusBadRequest, zone.Error())
	case errors.Is(err, errUnavailable):
		sale.ReplyError(w, http.StatusBadRequest, "Un producto ya no está disponible. Actualiza el catálogo.")
	default:
		if !s.replyKnown(w, err) {
			sale.ReplyProposal(w, s.log, id, err)
		}
	}
}

func priceCustomerOrder(ctx context.Context, tx pgx.Tx, install uuid.UUID, in customerOrder) (NewOrder, int64, error) {
	if in.Lat == nil || in.Lng == nil || math.Abs(*in.Lat) > 90 || math.Abs(*in.Lng) > 180 ||
		len(in.Lines) == 0 || len(in.Lines) > maxLines {
		return NewOrder{}, 0, ErrInvalidOrder
	}
	store, err := storeOf(ctx, tx, install)
	if err != nil {
		return NewOrder{}, 0, err
	}
	if store == nil {
		return NewOrder{}, 0, ErrInvalidOrder
	}
	if distanceMeters(store.Lat, store.Lng, *in.Lat, *in.Lng) > float64(store.RadiusM) {
		return NewOrder{}, 0, outsideZone(store.RadiusM)
	}
	products, err := productsOf(ctx, tx, install)
	if err != nil {
		return NewOrder{}, 0, err
	}
	available := make(map[uuid.UUID]Product, len(products))
	for _, product := range products {
		if product.Available {
			available[product.ID] = product
		}
	}
	order := NewOrder{ID: in.ID, Address: in.Address, Reference: in.Reference, Recipient: in.Recipient, DeliveryCents: store.DeliveryCents}
	for _, item := range in.Lines {
		product, ok := available[item.ProductID]
		if !ok {
			return NewOrder{}, 0, errUnavailable
		}
		delete(available, item.ProductID)
		order.Lines = append(order.Lines, Line{Name: product.Name, UnitCents: product.UnitCents, Quantity: item.Quantity})
	}
	total, err := order.normalize()
	return order, total, err
}

// proposeCustomerOrder saves the order, hidden until paid, and only then proposes it: a proposal SALE accepted always has
// its order. Retrying the same order proposes it again.
func (s *Service) proposeCustomerOrder(ctx context.Context, customer sale.Customer, pass string, in customerOrder) (string, error) {
	if in.ID == uuid.Nil || customer.Point.ID == uuid.Nil {
		return "", ErrInvalidOrder
	}
	total, err := s.saveCustomerOrder(ctx, customer, in)
	if err != nil {
		return "", err
	}
	return s.customerProposal(ctx, customer, pass, in.ID, total)
}

func (s *Service) saveCustomerOrder(ctx context.Context, customer sale.Customer, in customerOrder) (total int64, err error) {
	install := customer.InstallID
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialize retries and share the folio sequence with orders entered by the owner.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, install); err != nil {
			return err
		}
		var order NewOrder
		order, total, err = priceCustomerOrder(ctx, tx, install, in)
		if err != nil {
			return err
		}
		lines, err := json.Marshal(order.Lines)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO orders (id, install_id, folio, recipient, address, reference,
			lines, delivery_cents, total_cents, origin, pending_payment, lat, lng, qr_point_id)
			SELECT $1, $2, coalesce(max(folio), 0) + 1, $3, $4, $5, $6, $7, $8, 'customer', true, $9, $10, $11
			FROM orders WHERE install_id = $2 ON CONFLICT (id) DO NOTHING`, in.ID, install, order.Recipient,
			order.Address, order.Reference, lines, order.DeliveryCents, total, in.Lat, in.Lng, customer.Point.ID)
		if err != nil {
			return fmt.Errorf("save customer order: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		// A lost response can be retried only for the same destination and priced basket.
		var pending bool
		err = tx.QueryRow(ctx, `SELECT pending_payment FROM orders
			WHERE id = $1 AND install_id = $2 AND qr_point_id = $3 AND origin = 'customer'
			AND recipient = $4 AND address = $5 AND reference = $6 AND lines = $7
			AND delivery_cents = $8 AND lat = $9 AND lng = $10`,
			in.ID, install, customer.Point.ID, order.Recipient, order.Address, order.Reference,
			lines, order.DeliveryCents, in.Lat, in.Lng).Scan(&pending)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrInvalidOrder
		case err != nil:
			return err
		case !pending:
			return ErrAlreadyPaid
		}
		return nil
	})
	return total, err
}

func (s *Service) customerProposal(ctx context.Context, customer sale.Customer, pass string, id uuid.UUID, total int64) (string, error) {
	return s.sale.ProposeFrom(ctx, sale.CustomerScreen, sale.Proposal{
		SessionToken: pass, InstallID: customer.InstallID, AmountCents: total,
		Concept: "Pedido a domicilio", Metadata: map[string]string{"order_id": id.String()},
	})
}

func (s *Service) DeleteUnpaid(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM orders WHERE pending_payment AND created_at < now() - interval '1 day'`)
	return err
}
