package mandado_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"modulo/internal/mandado"
	"modulo/kit/sale"
	"modulo/kit/saletest"
	"modulo/migrations"
)

type module struct {
	core     *saletest.Core
	db       *pgxpool.Pool
	orders   *mandado.Service
	routes   *http.ServeMux
	events   http.Handler
	install  uuid.UUID
	moto1    sale.Team
	moto2    sale.Team
	merchant sale.Merchant
	// logs is what the module wrote, to prove secrets never reach them.
	logs *bytes.Buffer
	// tiles counts what the module asked the stand-in for Mapbox.
	tiles *tileServer
}

func newModule(t *testing.T) *module {
	t.Helper()
	db, core := saletest.DB(t, migrations.FS), saletest.NewCore(t)
	origins := sale.Origins{Customer: "https://sale.example", Team: "https://cobros.example", Merchant: "https://negocio.example"}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	tiles := newTileServer(t)
	orders := mandado.New(db, core.Client(t, "mandado"), origins, log,
		mandado.Maps{URL: tiles.URL, Token: mapboxToken, Secret: saletest.Secret})
	routes := http.NewServeMux()
	orders.Routes(routes)
	events, err := sale.Receiver(db, log, "mandado", saletest.Secret, sale.Handlers{
		sale.PaymentPaid: mandado.MarkPaid, mandado.PaymentClosedOutside: mandado.MarkClosedOutside,
	})
	if err != nil {
		t.Fatal(err)
	}
	install := uuid.New()
	m := &module{
		core: core, db: db, orders: orders, routes: routes, events: events, install: install,
		moto1:    sale.Team{InstallID: install, Point: sale.Point{ID: uuid.New(), Name: "Moto 1"}, Member: sale.Member{ID: "m-1"}},
		moto2:    sale.Team{InstallID: install, Point: sale.Point{ID: uuid.New(), Name: "Moto 2"}, Member: sale.Member{ID: "m-2"}},
		merchant: sale.Merchant{InstallID: install},
		logs:     logs, tiles: tiles,
	}
	m.openAs(m.moto2)
	m.openAs(m.moto1)
	core.SignIn(&m.merchant)
	return m
}

// openAs opens the team screen on that QR, which registers it as a delivery person.
func (m *module) openAs(team sale.Team) {
	m.core.SignInTeam(&team)
	if w := m.do("GET", "/reparto/entregas", ""); w.Code != http.StatusOK {
		panic("open the team screen: " + w.Body.String())
	}
}

func (m *module) do(method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer pase")
	m.routes.ServeHTTP(w, r)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var into T
	if err := json.Unmarshal(w.Body.Bytes(), &into); err != nil {
		t.Fatalf("%d %s: %v", w.Code, w.Body, err)
	}
	return into
}

func (m *module) create(t *testing.T, point uuid.UUID) mandado.Order {
	t.Helper()
	order, err := m.orders.Create(t.Context(), m.install, mandado.NewOrder{
		PointID: point, Recipient: "Doña Lupe", Address: "Calle 5 #20", Reference: "Casa azul",
		Lines: []mandado.Line{{Name: "Coca 600", Quantity: 2, UnitCents: 2200}, {Name: "Pan", Quantity: 1, UnitCents: 4500}}, DeliveryCents: 3000,
	})
	if err != nil {
		t.Fatal(err)
	}
	return order
}

func (m *module) courierOrders(t *testing.T, team sale.Team) []mandado.Order {
	t.Helper()
	m.core.SignInTeam(&team)
	return decode[struct{ Orders []mandado.Order }](t, m.do("GET", "/reparto/entregas", "")).Orders
}

func TestTheServerPricesTheOrderAndNumbersItInSequence(t *testing.T) {
	m := newModule(t)
	body := `{"point_id":"` + m.moto1.Point.ID.String() + `","recipient":" Juan ","address":"Calle 1","lines":[{"name":"Leche","quantity":3,"unit_cents":2850}],"delivery_cents":2500,"total_cents":1}`
	first := decode[mandado.Order](t, m.do("POST", "/panel/pedidos", body))
	second := decode[mandado.Order](t, m.do("POST", "/panel/pedidos", body))
	if first.TotalCents != 3*2850+2500 || first.Folio != 1 || second.Folio != 2 || first.Recipient != "Juan" || first.Courier != "Moto 1" {
		t.Errorf("%+v / %+v", first, second)
	}
	if first.Status != "pending" || first.Payment != "none" || !first.Open {
		t.Errorf("new order: %s %s open=%v", first.Status, first.Payment, first.Open)
	}
	if other, err := m.orders.Create(t.Context(), uuid.New(), mandado.NewOrder{}); err == nil {
		t.Errorf("another store created %+v", other)
	}
}

func TestSendingTheSameOrderTwiceSavesItOnce(t *testing.T) {
	m := newModule(t)
	id := uuid.NewString()
	body := `{"id":"` + id + `","point_id":"` + m.moto1.Point.ID.String() + `","address":"Calle 1","lines":[{"name":"Pan","quantity":1,"unit_cents":500}]}`
	first := decode[mandado.Order](t, m.do("POST", "/panel/pedidos", body))
	again := decode[mandado.Order](t, m.do("POST", "/panel/pedidos", body))
	if first.ID.String() != id || again.ID != first.ID || again.Folio != first.Folio {
		t.Errorf("%+v / %+v", first, again)
	}
	other := sale.Merchant{InstallID: uuid.New()}
	m.core.SignIn(&other)
	if w := m.do("POST", "/panel/pedidos", body); w.Code == http.StatusCreated {
		t.Errorf("another store reused the id: %d %s", w.Code, w.Body)
	}
}

func TestAnInvalidOrderIsNotSaved(t *testing.T) {
	m := newModule(t)
	point := m.moto1.Point.ID.String()
	line := `{"name":"Pan","quantity":1,"unit_cents":100}`
	for name, body := range map[string]string{
		"no address":              `{"point_id":"` + point + `","address":"  ","lines":[` + line + `]}`,
		"no products":             `{"point_id":"` + point + `","address":"Calle 1","lines":[]}`,
		"zero quantity":           `{"point_id":"` + point + `","address":"Calle 1","lines":[{"name":"Pan","quantity":0,"unit_cents":100}]}`,
		"negative price":          `{"point_id":"` + point + `","address":"Calle 1","lines":[{"name":"Pan","quantity":1,"unit_cents":-100}]}`,
		"negative fee":            `{"point_id":"` + point + `","address":"Calle 1","lines":[` + line + `],"delivery_cents":-500}`,
		"zero total":              `{"point_id":"` + point + `","address":"Calle 1","lines":[{"name":"Regalo","quantity":1,"unit_cents":0}]}`,
		"over $20,000":            `{"point_id":"` + point + `","address":"Calle 1","lines":[{"name":"Tele","quantity":2,"unit_cents":1500000}]}`,
		"address too long":        `{"point_id":"` + point + `","address":"` + strings.Repeat("a", 201) + `","lines":[` + line + `]}`,
		"NUL in the address":      `{"point_id":"` + point + `","address":"Calle\u0000 1","lines":[` + line + `]}`,
		"courier of another shop": `{"point_id":"` + uuid.NewString() + `","address":"Calle 1","lines":[` + line + `]}`,
		"unreadable body":         `{`,
	} {
		if w := m.do("POST", "/panel/pedidos", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	var saved int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM orders`).Scan(&saved); err != nil || saved != 0 {
		t.Errorf("saved %d invalid orders: %v", saved, err)
	}
}

func TestWithoutTheOwnerPassNothingOfTheStoreShows(t *testing.T) {
	m := newModule(t)
	order := m.create(t, m.moto1.Point.ID)
	m.core.SignIn(nil)
	for _, route := range [][2]string{
		{"GET", "/panel/pedidos"}, {"POST", "/panel/pedidos"},
		{"PUT", "/panel/pedidos/" + order.ID.String() + "/repartidor"}, {"POST", "/panel/pedidos/" + order.ID.String() + "/cancelar"},
	} {
		if w := m.do(route[0], route[1], `{}`); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: %d", route[0], route[1], w.Code)
		}
	}
	other := sale.Merchant{InstallID: uuid.New()}
	m.core.SignIn(&other)
	got := decode[struct{ Orders []mandado.Order }](t, m.do("GET", "/panel/pedidos", ""))
	if len(got.Orders) != 0 {
		t.Errorf("another store sees %d orders", len(got.Orders))
	}
}

func TestEachCourierSeesOnlyTheirOwnOrders(t *testing.T) {
	m := newModule(t)
	mine, theirs := m.create(t, m.moto1.Point.ID), m.create(t, m.moto2.Point.ID)
	if got := m.courierOrders(t, m.moto1); len(got) != 1 || got[0].ID != mine.ID || got[0].Address != "Calle 5 #20" {
		t.Fatalf("Moto 1 sees %+v", got)
	}
	m.core.SignInTeam(&m.moto1)
	for _, path := range []string{"salir", "entregar", "regresar", "cobro"} {
		if w := m.do("POST", "/reparto/entregas/"+theirs.ID.String()+"/"+path, `{}`); w.Code != http.StatusNotFound {
			t.Errorf("Moto 1 could %s Moto 2's order: %d", path, w.Code)
		}
	}
	elsewhere := sale.Team{InstallID: uuid.New(), Point: m.moto1.Point, Member: sale.Member{ID: "x"}}
	if got := m.courierOrders(t, elsewhere); len(got) != 0 {
		t.Errorf("the same QR in another store sees %d orders", len(got))
	}
	m.core.SignInTeam(nil)
	if w := m.do("GET", "/reparto/entregas", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("without a pass: %d", w.Code)
	}
}

func TestTheCourierLeavesDeliversAndIsRecorded(t *testing.T) {
	m := newModule(t)
	order := m.create(t, m.moto1.Point.ID)
	m.core.SignInTeam(&m.moto1)
	step := func(path string) int {
		return m.do("POST", "/reparto/entregas/"+order.ID.String()+"/"+path, "").Code
	}
	if step("salir") != http.StatusNoContent || m.courierOrders(t, m.moto1)[0].Status != "out" {
		t.Fatal("did not go out")
	}
	if step("regresar") != http.StatusNoContent || m.courierOrders(t, m.moto1)[0].Status != "returned" {
		t.Fatal("did not come back")
	}
	if step("entregar") != http.StatusNoContent || m.courierOrders(t, m.moto1)[0].Status != "delivered" {
		t.Fatal("was not delivered")
	}
	if code := step("salir"); code != http.StatusConflict {
		t.Errorf("going out after delivering: %d", code)
	}
	if code := step("volar"); code != http.StatusNotFound {
		t.Errorf("a step that doesn't exist: %d", code)
	}
	var by string
	if err := m.db.QueryRow(t.Context(), `SELECT delivered_by FROM orders WHERE id = $1`, order.ID).Scan(&by); err != nil || by != "m-1" {
		t.Errorf("delivered by %q: %v", by, err)
	}
}

func TestChargingProposesTheSavedTotalFromTheTeamScreen(t *testing.T) {
	m := newModule(t)
	order := m.create(t, m.moto1.Point.ID)
	m.core.SignInTeam(&m.moto1)
	if w := m.do("POST", "/reparto/entregas/"+order.ID.String()+"/cobro", `{"amount_cents":1}`); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	sent := m.core.Proposals()
	if len(sent) != 1 {
		t.Fatalf("%d proposals", len(sent))
	}
	got := sent[0]
	if got.AmountCents != 2*2200+4500+3000 || got.Screen != sale.TeamScreen || got.Concept != "Pedido 1 a domicilio" ||
		got.Metadata["order_id"] != order.ID.String() || got.InstallID != m.install || got.SessionToken != "pase" {
		t.Errorf("%+v", got)
	}
}

func TestAPaidOrCancelledOrderIsNotChargedAgain(t *testing.T) {
	m := newModule(t)
	paid, cancelled := m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID)
	m.pay(t, paid, "event-1")
	if w := m.do("POST", "/panel/pedidos/"+cancelled.ID.String()+"/cancelar", ""); w.Code != http.StatusNoContent {
		t.Fatalf("cancel: %d", w.Code)
	}
	m.core.SignInTeam(&m.moto1)
	for name, order := range map[string]mandado.Order{"paid": paid, "cancelled": cancelled} {
		if w := m.do("POST", "/reparto/entregas/"+order.ID.String()+"/cobro", ""); w.Code != http.StatusConflict {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if n := len(m.core.Proposals()); n != 0 {
		t.Errorf("proposed %d times", n)
	}
}

func (m *module) pay(t *testing.T, order mandado.Order, eventID string) {
	t.Helper()
	m.payWith(t, order, eventID, uuid.New())
}

func (m *module) payWith(t *testing.T, order mandado.Order, eventID string, payment uuid.UUID) {
	t.Helper()
	paid := sale.Payment{InstallID: m.install, PaymentID: payment, AmountCents: 1, Metadata: map[string]string{"order_id": order.ID.String()}}
	if status := saletest.SendEvent(t, m.events, eventID, sale.PaymentPaid, paid); status != http.StatusNoContent {
		t.Fatalf("event: %d", status)
	}
}

func (m *module) closeOutside(t *testing.T, order mandado.Order, eventID string) {
	t.Helper()
	closed := sale.Payment{InstallID: m.install, PaymentID: uuid.New(), AmountCents: order.TotalCents, Metadata: map[string]string{"order_id": order.ID.String()}}
	if status := saletest.SendEvent(t, m.events, eventID, mandado.PaymentClosedOutside, closed); status != http.StatusNoContent {
		t.Fatalf("event: %d", status)
	}
}

func (m *module) seen(t *testing.T, order mandado.Order) mandado.Order {
	t.Helper()
	got, err := m.orders.StoreOrders(t.Context(), m.install)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range got {
		if one.ID == order.ID {
			return one
		}
	}
	t.Fatalf("order %d is not in the owner's list", order.Folio)
	return mandado.Order{}
}

func TestPaymentsAndCashArriveAsEvents(t *testing.T) {
	m := newModule(t)
	paid, cash, both := m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID)
	payment := uuid.New()
	m.payWith(t, paid, "e-1", payment)
	m.payWith(t, paid, "e-1", payment)
	m.payWith(t, paid, "e-1b", payment)
	m.closeOutside(t, cash, "e-2")
	m.pay(t, both, "e-3")
	m.closeOutside(t, both, "e-4")
	if got := m.seen(t, paid); got.Payment != "paid" || got.ExtraPayments != 0 {
		t.Errorf("paid: %s, %d extra", got.Payment, got.ExtraPayments)
	}
	if got := m.seen(t, cash).Payment; got != "cash" {
		t.Errorf("cash: %s", got)
	}
	if got := m.seen(t, both).Payment; got != "paid" {
		t.Errorf("cash hid a payment SALE proved: %s", got)
	}
	stranger := sale.Payment{InstallID: uuid.New(), PaymentID: uuid.New(), Metadata: map[string]string{"order_id": cash.ID.String()}}
	saletest.SendEvent(t, m.events, "e-5", sale.PaymentPaid, stranger)
	if got := m.seen(t, cash).Payment; got != "cash" {
		t.Errorf("another store's payment changed the order: %s", got)
	}
	if status := saletest.SendEvent(t, m.events, "e-6", sale.PaymentPaid, sale.Payment{InstallID: m.install, Metadata: map[string]string{}}); status != http.StatusNoContent {
		t.Errorf("a payment without an order: %d", status)
	}
}

func TestASecondPaidChargeIsCountedToReturn(t *testing.T) {
	m := newModule(t)
	order := m.create(t, m.moto1.Point.ID)
	m.pay(t, order, "e-1")
	m.pay(t, order, "e-2")
	if got := m.seen(t, order); got.Payment != "paid" || got.ExtraPayments != 1 {
		t.Errorf("%s, %d extra", got.Payment, got.ExtraPayments)
	}
}

func TestAnOrderPaidAfterBeingCancelledComesBack(t *testing.T) {
	m := newModule(t)
	order := m.create(t, m.moto1.Point.ID)
	if w := m.do("POST", "/panel/pedidos/"+order.ID.String()+"/cancelar", ""); w.Code != http.StatusNoContent {
		t.Fatalf("cancel: %d", w.Code)
	}
	m.pay(t, order, "e-1")
	if got := m.seen(t, order); got.Status != "pending" || got.Payment != "paid" || !got.Open {
		t.Errorf("%s %s open=%v", got.Status, got.Payment, got.Open)
	}
}

func TestTheOwnerReassignsOrCancelsWhatIsNotDone(t *testing.T) {
	m := newModule(t)
	moving, prepaid, delivered, done := m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID)
	m.core.SignInTeam(&m.moto1)
	m.do("POST", "/reparto/entregas/"+moving.ID.String()+"/salir", "")
	m.do("POST", "/reparto/entregas/"+delivered.ID.String()+"/entregar", "")
	m.do("POST", "/reparto/entregas/"+done.ID.String()+"/entregar", "")
	m.pay(t, prepaid, "e-1")
	m.pay(t, done, "e-2")
	to := `{"point_id":"` + m.moto2.Point.ID.String() + `"}`
	reassign := func(order mandado.Order, body string) int {
		return m.do("PUT", "/panel/pedidos/"+order.ID.String()+"/repartidor", body).Code
	}
	cancel := func(order mandado.Order) int {
		return m.do("POST", "/panel/pedidos/"+order.ID.String()+"/cancelar", "").Code
	}

	for name, order := range map[string]mandado.Order{"on its way": moving, "paid by link before leaving": prepaid} {
		if code := reassign(order, to); code != http.StatusNoContent {
			t.Errorf("reassign %s: %d", name, code)
		}
	}
	if got := m.courierOrders(t, m.moto2); len(got) != 2 || got[0].Status != "pending" {
		t.Errorf("Moto 2 sees %+v", got)
	}
	for name, order := range map[string]mandado.Order{"delivered": delivered, "delivered and paid": done} {
		if code := reassign(order, to); code != http.StatusConflict {
			t.Errorf("reassign %s: %d", name, code)
		}
	}
	if code := reassign(moving, `{"point_id":"`+uuid.NewString()+`"}`); code != http.StatusBadRequest {
		t.Errorf("reassign to a QR that is not a courier: %d", code)
	}
	if code := cancel(done); code != http.StatusConflict {
		t.Errorf("cancel a delivered and paid order: %d", code)
	}
	for name, order := range map[string]mandado.Order{"delivered and unpaid": delivered, "paid, not delivered": prepaid} {
		if code := cancel(order); code != http.StatusNoContent {
			t.Errorf("cancel %s: %d", name, code)
		}
	}
	if got := m.seen(t, prepaid); got.Status != "cancelled" || got.Payment != "paid" {
		t.Errorf("a cancelled paid order shows %s %s", got.Status, got.Payment)
	}
	other := sale.Merchant{InstallID: uuid.New()}
	m.core.SignIn(&other)
	if code := cancel(moving); code != http.StatusNotFound {
		t.Errorf("another store cancelled: %d", code)
	}
}

func TestTodaysSummaryPerCourier(t *testing.T) {
	m := newModule(t)
	paid, cash := m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID)
	m.create(t, m.moto1.Point.ID)
	m.core.SignInTeam(&m.moto1)
	m.do("POST", "/reparto/entregas/"+paid.ID.String()+"/entregar", "")
	m.do("POST", "/reparto/entregas/"+cash.ID.String()+"/entregar", "")
	m.pay(t, paid, "e-1")
	m.closeOutside(t, cash, "e-2")
	got := decode[struct{ Couriers []mandado.Courier }](t, m.do("GET", "/panel/pedidos", "")).Couriers
	if len(got) != 2 || got[0].Name != "Moto 1" || got[1].Name != "Moto 2" {
		t.Fatalf("%+v", got)
	}
	want := mandado.Courier{PointID: m.moto1.Point.ID, Name: "Moto 1", Open: 1, Delivered: 2, PaidCents: paid.TotalCents, CashCents: cash.TotalCents}
	if got[0] != want {
		t.Errorf("Moto 1: %+v, want %+v", got[0], want)
	}
}

func TestDeliveryDataIsForgottenAfter30Days(t *testing.T) {
	m := newModule(t)
	old, recent, open := m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID)
	if _, err := m.db.Exec(t.Context(), `UPDATE orders SET lat=20,lng=-100 WHERE install_id=$1`, m.install); err != nil {
		t.Fatal(err)
	}
	m.pay(t, old, "e-1")
	m.pay(t, recent, "e-2")
	for id, delivered := range map[uuid.UUID]string{old.ID: "31 days", recent.ID: "29 days"} {
		if _, err := m.db.Exec(t.Context(), `UPDATE orders SET created_at = now() - interval '40 days', delivered_at = now() - $2::interval WHERE id = $1`, id, delivered); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.db.Exec(t.Context(), `UPDATE orders SET created_at = now() - interval '40 days' WHERE id = $1`, open.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.orders.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	var address, recipient, reference string
	var retained int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM orders WHERE lat IS NOT NULL OR lng IS NOT NULL`).Scan(&retained); err != nil || retained != 2 {
		t.Fatalf("retained points: %d %v", retained, err)
	}
	var lines int
	if err := m.db.QueryRow(t.Context(), `SELECT address, recipient, reference, jsonb_array_length(lines) FROM orders WHERE id = $1`, old.ID).Scan(&address, &recipient, &reference, &lines); err != nil {
		t.Fatal(err)
	}
	if address != "" || recipient != "" || reference != "" || lines != 2 {
		t.Errorf("left %q %q %q, %d products", address, recipient, reference, lines)
	}
	for name, id := range map[string]uuid.UUID{"delivered 29 days ago": recent.ID, "still open": open.ID} {
		if err := m.db.QueryRow(t.Context(), `SELECT address FROM orders WHERE id = $1`, id).Scan(&address); err != nil || address == "" {
			t.Errorf("forgot one %s: %v", name, err)
		}
	}
}

func TestTheFormSuggestsProductsAndTheLastFee(t *testing.T) {
	m := newModule(t)
	m.create(t, m.moto1.Point.ID)
	got := decode[struct {
		Products      []mandado.Suggestion
		DeliveryCents int64 `json:"delivery_cents"`
	}](t, m.do("GET", "/panel/pedidos", ""))
	if got.DeliveryCents != 3000 || len(got.Products) != 2 || got.Products[0] != (mandado.Suggestion{Name: "Coca 600", UnitCents: 2200}) {
		t.Errorf("%+v", got)
	}
}

func TestScreensOpenOnlyInTheirApp(t *testing.T) {
	m := newModule(t)
	for path, origin := range map[string]string{"/reparto": "https://cobros.example", "/panel": "https://negocio.example", "/privacidad": "'none'"} {
		w := m.do("GET", path, "")
		if w.Code != http.StatusOK || !strings.HasSuffix(w.Header().Get("Content-Security-Policy"), "frame-ancestors "+origin) {
			t.Errorf("%s: %d %s", path, w.Code, w.Header().Get("Content-Security-Policy"))
		}
	}
	if w := m.do("GET", "/secreto.js", ""); w.Code != http.StatusNotFound {
		t.Errorf("served a file that is not a screen asset: %d", w.Code)
	}
}

func TestPaidAfterCashIsCountedToReturn(t *testing.T) {
	m := newModule(t)
	order := m.create(t, m.moto1.Point.ID)
	m.closeOutside(t, order, "e-1")
	m.pay(t, order, "e-2")
	if got := m.seen(t, order); got.Payment != "paid" || got.ExtraPayments != 1 {
		t.Errorf("%s, %d extra", got.Payment, got.ExtraPayments)
	}
}

func TestMoneyToReturnStaysInTheOwnerListAfterToday(t *testing.T) {
	m := newModule(t)
	cancelled, twice, done := m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID), m.create(t, m.moto1.Point.ID)
	m.pay(t, cancelled, "e-1")
	m.do("POST", "/panel/pedidos/"+cancelled.ID.String()+"/cancelar", "")
	m.pay(t, twice, "e-2")
	m.pay(t, twice, "e-3")
	m.pay(t, done, "e-4")
	if _, err := m.db.Exec(t.Context(), `UPDATE orders SET delivered_at = now() - interval '3 days' WHERE id = ANY($1)`, []uuid.UUID{twice.ID, done.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `UPDATE orders SET cancelled_at = now() - interval '3 days' WHERE id = $1`, cancelled.ID); err != nil {
		t.Fatal(err)
	}
	got, err := m.orders.StoreOrders(t.Context(), m.install)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Errorf("the owner sees %d orders, want the cancelled paid one and the one paid twice: %+v", len(got), got)
	}
}

func TestAnOpenOrderKeepsItsAddress(t *testing.T) {
	m := newModule(t)
	order := m.create(t, m.moto1.Point.ID)
	if _, err := m.db.Exec(t.Context(), `UPDATE orders SET created_at = now() - interval '40 days', delivered_at = now() - interval '31 days' WHERE id = $1`, order.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.orders.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := m.seen(t, order); got.Forgotten || got.Address == "" {
		t.Errorf("forgot a delivered order still waiting for its payment: %+v", got)
	}
}
