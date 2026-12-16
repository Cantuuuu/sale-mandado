package mandado

import (
	"embed"
	"errors"
	"html/template"
	"net/http"

	"github.com/google/uuid"

	"modulo/kit/sale"
)

//go:embed screens
var files embed.FS

var pages = template.Must(template.ParseFS(files, "screens/*.html"))

var assets = map[string]bool{"mandado.css": true, "common.js": true, "panel.js": true, "reparto.js": true}

// Routes gives each screen of the manifest its own routes: who sees what, in kit/contract/screens.md.
func (s *Service) Routes(mux *http.ServeMux) {
	// team: the delivery person, in SALE Cobros, on their own QR. Only that QR's orders.
	mux.HandleFunc("GET /reparto", s.page("reparto.html", s.origins.Team))
	mux.HandleFunc("GET /reparto/entregas", s.sale.AsTeam(s.log, s.courierOrders))
	mux.HandleFunc("POST /reparto/entregas/{id}/cobro", s.sale.AsTeam(s.log, s.charge))
	mux.HandleFunc("POST /reparto/entregas/{id}/{step}", s.sale.AsTeam(s.log, s.advance))
	// merchant: the owner, in SALE Negocio. Everything of the store, through AsMerchant.
	mux.HandleFunc("GET /panel", s.page("panel.html", s.origins.Merchant))
	mux.HandleFunc("GET /panel/pedidos", s.sale.AsMerchant(s.log, s.storeOrders))
	mux.HandleFunc("POST /panel/pedidos", s.sale.AsMerchant(s.log, s.create))
	mux.HandleFunc("PUT /panel/pedidos/{id}/repartidor", s.sale.AsMerchant(s.log, s.reassign))
	mux.HandleFunc("POST /panel/pedidos/{id}/cancelar", s.sale.AsMerchant(s.log, s.cancel))
	// Public: the privacy notice for the people whose address the store writes down.
	mux.HandleFunc("GET /privacidad", s.page("privacidad.html", "'none'"))
	mux.HandleFunc("GET /{file}", func(w http.ResponseWriter, r *http.Request) {
		if name := r.PathValue("file"); assets[name] {
			http.ServeFileFS(w, r, files, "screens/"+name)
			return
		}
		http.NotFound(w, r)
	})
}

func (s *Service) page(name, origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		sale.Render(w, s.log, pages, name, origin, map[string]any{"ForgetAfterDays": ForgetAfterDays})
	}
}

func (s *Service) courierOrders(w http.ResponseWriter, r *http.Request, team sale.Team) {
	if err := s.SawCourier(r.Context(), team.InstallID, team.Point); err != nil {
		s.fail(w, err)
		return
	}
	orders, err := s.CourierOrders(r.Context(), team.InstallID, team.Point.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"courier": team.Point.Name, "orders": orders})
}

func (s *Service) advance(w http.ResponseWriter, r *http.Request, team sale.Team) {
	id, ok := orderID(w, r)
	if !ok {
		return
	}
	s.replyChange(w, s.Advance(r.Context(), team, id, Step(r.PathValue("step"))))
}

func (s *Service) charge(w http.ResponseWriter, r *http.Request, team sale.Team) {
	id, ok := orderID(w, r)
	if !ok {
		return
	}
	proposal, err := s.Charge(r.Context(), team, sale.Pass(r), id)
	if s.replyKnown(w, err) {
		return
	}
	sale.ReplyProposal(w, s.log, proposal, err)
}

func (s *Service) storeOrders(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	ctx := r.Context()
	orders, err := s.StoreOrders(ctx, merchant.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	couriers, err := s.Couriers(ctx, merchant.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	products, delivery, err := s.Suggestions(ctx, merchant.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{
		"orders": orders, "couriers": couriers, "products": products,
		"delivery_cents": delivery, "test_amount_cents": merchant.TestAmountCents,
	})
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	var order NewOrder
	if !sale.ReadJSON(w, r, &order) {
		return
	}
	created, err := s.Create(r.Context(), merchant.InstallID, order)
	if s.replyKnown(w, err) {
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	sale.Reply(w, http.StatusCreated, created)
}

func (s *Service) reassign(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, ok := orderID(w, r)
	if !ok {
		return
	}
	var in struct {
		PointID uuid.UUID `json:"point_id"`
	}
	if !sale.ReadJSON(w, r, &in) {
		return
	}
	s.replyChange(w, s.Reassign(r.Context(), merchant.InstallID, id, in.PointID))
}

func (s *Service) cancel(w http.ResponseWriter, r *http.Request, merchant sale.Merchant) {
	id, ok := orderID(w, r)
	if !ok {
		return
	}
	s.replyChange(w, s.Cancel(r.Context(), merchant.InstallID, id))
}

func orderID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		sale.ReplyError(w, http.StatusNotFound, "Ese pedido ya no está. Actualiza la lista.")
		return uuid.Nil, false
	}
	return id, true
}

func (s *Service) replyChange(w http.ResponseWriter, err error) {
	if s.replyKnown(w, err) {
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// replyKnown answers the errors a person can act on and says whether it did.
func (s *Service) replyKnown(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrInvalidOrder):
		sale.ReplyError(w, http.StatusBadRequest, "Revisa el pedido: falta el domicilio, algún producto o se pasa de $20,000.")
	case errors.Is(err, ErrUnknownCourier):
		sale.ReplyError(w, http.StatusBadRequest, "Elige uno de tus repartidores.")
	case errors.Is(err, ErrNotFound):
		sale.ReplyError(w, http.StatusNotFound, "Ese pedido ya no está. Actualiza la lista.")
	case errors.Is(err, ErrClosed):
		sale.ReplyError(w, http.StatusConflict, "Ese pedido ya cambió. Actualiza la lista.")
	case errors.Is(err, ErrAlreadyPaid):
		sale.ReplyError(w, http.StatusConflict, "Ese pedido ya está pagado.")
	default:
		return false
	}
	return true
}

func (s *Service) fail(w http.ResponseWriter, err error) {
	s.log.Error("mandado request failed", "error", err)
	sale.ReplyError(w, http.StatusInternalServerError, "Algo falló. Intenta otra vez.")
}
