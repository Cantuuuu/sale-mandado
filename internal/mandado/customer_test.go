package mandado_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"modulo/internal/mandado"
	"modulo/kit/sale"
)

func TestCustomerOrderUsesStorePricesAndStaysHiddenUntilPaid(t *testing.T) {
	m := newModule(t)
	product := uuid.NewString()
	m.do("PUT", "/panel/tienda", `{"lat":20.59,"lng":-100.39,"delivery_cents":4000,"radius_m":3000}`)
	m.do("POST", "/panel/productos", fmt.Sprintf(`{"id":%q,"name":"Pan","unit_cents":500,"available":true}`, product))
	customer := sale.Customer{InstallID: m.install, Point: sale.Point{ID: uuid.New()}}
	m.core.OpenAsCustomer(&customer)
	id := uuid.New()
	body := fmt.Sprintf(`{"id":%q,"accepted_privacy":true,"lat":20.59,"lng":-100.39,"address":"Calle 1","lines":[{"product_id":%q,"quantity":2,"unit_cents":1}],"delivery_cents":1}`, id, product)
	for _, invalid := range []string{
		strings.Replace(body, "true", "false", 1),
		strings.Replace(body, "20.59", "21.59", 1),
		strings.Replace(body, product, uuid.NewString(), 1),
	} {
		if w := m.do("POST", "/pedir/pedido", invalid); w.Code != http.StatusBadRequest {
			t.Errorf("invalid order: %d %s", w.Code, w.Body)
		}
	}
	for range 2 {
		if w := m.do("POST", "/pedir/pedido", body); w.Code != http.StatusCreated {
			t.Fatalf("create order: %d %s", w.Code, w.Body)
		}
	}
	proposals := m.core.Proposals()
	for _, changed := range []string{
		strings.Replace(body, "20.59", "21.59", 1),
		strings.Replace(body, product, uuid.NewString(), 1),
		strings.Replace(body, "Calle 1", "Calle 2", 1),
	} {
		if w := m.do("POST", "/pedir/pedido", changed); w.Code < 400 || w.Code >= 500 {
			t.Errorf("changed retry: %d", w.Code)
		}
	}
	if len(m.core.Proposals()) != len(proposals) {
		t.Error("a different request reused the saved order")
	}
	if len(proposals) != 2 {
		t.Fatalf("got %d proposals", len(proposals))
	}
	for _, p := range proposals {
		if p.AmountCents != 5000 || p.Metadata["order_id"] != id.String() || p.Concept != "Pedido a domicilio" {
			t.Errorf("proposal: %+v", p)
		}
	}
	var pending bool
	if err := m.db.QueryRow(t.Context(), `SELECT pending_payment FROM orders WHERE id = $1 AND install_id = $2
		AND point_id IS NULL AND origin = 'customer' AND qr_point_id = $3 AND lat = 20.59 AND lng = -100.39`,
		id, m.install, customer.Point.ID).Scan(&pending); err != nil || !pending {
		t.Fatalf("pending: %v, %v", pending, err)
	}
	list := func() []mandado.Order {
		return decode[struct{ Orders []mandado.Order }](t, m.do("GET", "/panel/pedidos", "")).Orders
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("pending orders are visible: %+v", got)
	}
	ownerBody := fmt.Sprintf(`{"id":%q,"point_id":%q,"address":"Calle 2","lines":[{"name":"Pan","quantity":1,"unit_cents":500}]}`,
		id, m.moto1.Point.ID)
	if w := m.do("POST", "/panel/pedidos", ownerBody); w.Code != http.StatusNotFound {
		t.Errorf("owner order retry exposed the pending order: %d", w.Code)
	}
	m.pay(t, mandado.Order{ID: id}, "customer-paid")
	if got := list(); len(got) != 1 || got[0].Payment != "paid" || got[0].TotalCents != 5000 {
		t.Fatalf("paid orders: %+v", got)
	}
	other := sale.Merchant{InstallID: uuid.New()}
	m.core.SignIn(&other)
	if got := list(); len(got) != 0 {
		t.Fatalf("another store saw the order: %+v", got)
	}
}

func TestCustomerCatalogAndMapRequireTheirOwnPass(t *testing.T) {
	m := newModule(t)
	m.do("PUT", "/panel/tienda", `{"lat":20.59,"lng":-100.39,"delivery_cents":4000,"radius_m":3000}`)
	m.do("POST", "/panel/productos", fmt.Sprintf(`{"id":%q,"name":"Pan","unit_cents":500,"available":true}`, uuid.New()))
	m.do("POST", "/panel/productos", fmt.Sprintf(`{"id":%q,"name":"Leche","unit_cents":500,"available":false}`, uuid.New()))
	for _, route := range []string{"/pedir/tienda", "/pedir/mapa"} {
		if w := m.do("GET", route, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("without a customer pass: %d %s", w.Code, w.Body)
		}
	}
	customer := sale.Customer{InstallID: m.install, Point: sale.Point{ID: uuid.New()}}
	m.core.OpenAsCustomer(&customer)
	catalog := decode[storeView](t, m.do("GET", "/pedir/tienda?install_id="+uuid.NewString(), ""))
	if catalog.Store == nil || len(catalog.Products) != 1 || catalog.Products[0].Name != "Pan" {
		t.Fatalf("catalog: %+v", catalog)
	}
	if ticket := decode[struct{ Ticket string }](t, m.do("GET", "/pedir/mapa", "")); ticket.Ticket == "" {
		t.Fatal("missing map ticket")
	}
	customer.InstallID = uuid.New()
	m.core.OpenAsCustomer(&customer)
	catalog = decode[storeView](t, m.do("GET", "/pedir/tienda?install_id="+m.install.String(), ""))
	if catalog.Store != nil || len(catalog.Products) != 0 {
		t.Fatalf("another store's catalog: %+v", catalog)
	}
}

func TestOnlyOldUnpaidCustomerOrdersAreDeleted(t *testing.T) {
	m := newModule(t)
	old := m.create(t, m.moto1.Point.ID)
	paid := m.create(t, m.moto1.Point.ID)
	recent := m.create(t, m.moto1.Point.ID)
	if _, err := m.db.Exec(t.Context(), `UPDATE orders SET origin = 'customer', point_id = NULL,
		pending_payment = true, created_at = CASE WHEN id = $1 THEN now() ELSE now() - interval '25 hours' END`, recent.ID); err != nil {
		t.Fatal(err)
	}
	m.pay(t, paid, "customer-cleanup-paid")
	if err := m.orders.DeleteUnpaid(t.Context()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM orders WHERE id <> $1`, old.ID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("remaining orders: %d, %v", count, err)
	}
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM orders WHERE id = $1`, old.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expired orders: %d, %v", count, err)
	}
}

func TestARejectedProposalLeavesTheOrderHiddenAndARetryProposesItAgain(t *testing.T) {
	m := newModule(t)
	product := uuid.NewString()
	m.do("PUT", "/panel/tienda", `{"lat":20.59,"lng":-100.39,"delivery_cents":4000,"radius_m":3000}`)
	m.do("POST", "/panel/productos", fmt.Sprintf(`{"id":%q,"name":"Pan","unit_cents":500,"available":true}`, product))
	customer := sale.Customer{InstallID: m.install, Point: sale.Point{ID: uuid.New()}}
	m.core.OpenAsCustomer(&customer)
	body := fmt.Sprintf(`{"id":%q,"accepted_privacy":true,"lat":20.59,"lng":-100.39,"address":"Calle 1","lines":[{"product_id":%q,"quantity":1}]}`, uuid.New(), product)
	m.core.Reject("El cobro no se pudo preparar.")
	if w := m.do("POST", "/pedir/pedido", body); w.Code != http.StatusConflict {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if orders := decode[struct{ Orders []mandado.Order }](t, m.do("GET", "/panel/pedidos", "")).Orders; len(orders) != 0 {
		t.Errorf("unpaid order shows: %+v", orders)
	}
	m.core.Reject("")
	if w := m.do("POST", "/pedir/pedido", body); w.Code != http.StatusCreated {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	if got := m.core.Proposals(); len(got) != 1 || got[0].AmountCents != 500+4000 || got[0].Screen != sale.CustomerScreen {
		t.Errorf("%+v", got)
	}
}
