package mandado_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"modulo/internal/mandado"
	"modulo/kit/sale"
)

const mapboxToken = "pk.test-token-that-must-not-leak"

// tileServer stands in for Mapbox: it answers a tiny PNG and remembers what it was asked.
type tileServer struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
	fail  bool
	big   bool
}

func newTileServer(t *testing.T) *tileServer {
	tiles := &tileServer{}
	tiles.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tiles.mu.Lock()
		defer tiles.mu.Unlock()
		tiles.asked = append(tiles.asked, r.URL.String())
		if tiles.fail {
			http.Error(w, "Invalid token "+r.URL.Query().Get("access_token"), http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		if tiles.big {
			_, _ = w.Write(make([]byte, 3<<20))
			return
		}
		_, _ = w.Write([]byte("\x89PNG tile"))
	}))
	t.Cleanup(tiles.Close)
	return tiles
}

func (tiles *tileServer) refuse() {
	tiles.mu.Lock()
	defer tiles.mu.Unlock()
	tiles.fail = true
}

func (tiles *tileServer) requests() []string {
	tiles.mu.Lock()
	defer tiles.mu.Unlock()
	return append([]string(nil), tiles.asked...)
}

type storeView struct {
	Store    *mandado.Store
	Products []mandado.Product
}

func (m *module) store(t *testing.T) storeView {
	t.Helper()
	return decode[storeView](t, m.do("GET", "/panel/tienda", ""))
}

func (m *module) ticket(t *testing.T) string {
	t.Helper()
	return decode[struct{ Ticket string }](t, m.do("GET", "/panel/mapa", "")).Ticket
}

func TestTheOwnerSavesTheStoreAndItStays(t *testing.T) {
	m := newModule(t)
	if got := m.store(t); got.Store != nil || len(got.Products) != 0 {
		t.Fatalf("new store: %+v", got)
	}
	w := m.do("PUT", "/panel/tienda", `{"lat":20.5888,"lng":-100.3899,"delivery_cents":4000,"radius_m":3000}`)
	if w.Code != http.StatusNoContent {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	m.do("PUT", "/panel/tienda", `{"lat":20.59,"lng":-100.39,"delivery_cents":4500,"radius_m":2500}`)
	got := m.store(t).Store
	if got == nil || got.Lat != 20.59 || got.Lng != -100.39 || got.DeliveryCents != 4500 || got.RadiusM != 2500 {
		t.Errorf("%+v", got)
	}
}

func TestAStoreWithImpossibleValuesIsNotSaved(t *testing.T) {
	m := newModule(t)
	for name, body := range map[string]string{
		"latitude":         `{"lat":91,"lng":-100,"delivery_cents":0,"radius_m":1000}`,
		"longitude":        `{"lat":20,"lng":-181,"delivery_cents":0,"radius_m":1000}`,
		"negative fee":     `{"lat":20,"lng":-100,"delivery_cents":-1,"radius_m":1000}`,
		"fee too high":     `{"lat":20,"lng":-100,"delivery_cents":2000001,"radius_m":1000}`,
		"no radius":        `{"lat":20,"lng":-100,"delivery_cents":0,"radius_m":0}`,
		"radius too large": `{"lat":20,"lng":-100,"delivery_cents":0,"radius_m":50001}`,
	} {
		if w := m.do("PUT", "/panel/tienda", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if got := m.store(t).Store; got != nil {
		t.Errorf("saved %+v", got)
	}
}

func TestTheOwnerKeepsACatalog(t *testing.T) {
	m := newModule(t)
	id := uuid.NewString()
	body := `{"id":"` + id + `","name":" Coca-Cola 600 ml ","unit_cents":2200,"available":true}`
	created := decode[mandado.Product](t, m.do("POST", "/panel/productos", body))
	// The answer was lost and the screen sent it again: still one.
	again := m.do("POST", "/panel/productos", body)
	if created.ID.String() != id || created.Name != "Coca-Cola 600 ml" || again.Code != http.StatusCreated {
		t.Fatalf("%+v / %d %s", created, again.Code, again.Body)
	}
	if w := m.do("POST", "/panel/productos", `{"id":"`+uuid.NewString()+`","name":"coca-cola 600 ML","unit_cents":100}`); w.Code != http.StatusConflict {
		t.Errorf("same name twice: %d %s", w.Code, w.Body)
	}
	m.do("POST", "/panel/productos", `{"id":"`+uuid.NewString()+`","name":"Bolillo","unit_cents":300,"available":true}`)
	if w := m.do("PUT", "/panel/productos/"+id, `{"name":"Coca-Cola 600 ml","unit_cents":2400,"available":false}`); w.Code != http.StatusNoContent {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	products := m.store(t).Products
	if len(products) != 2 || products[0].Name != "Bolillo" || products[1].UnitCents != 2400 || products[1].Available {
		t.Errorf("%+v", products)
	}
	if w := m.do("DELETE", "/panel/productos/"+id, ""); w.Code != http.StatusNoContent {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if products := m.store(t).Products; len(products) != 1 {
		t.Errorf("after deleting: %+v", products)
	}
}

func TestAProductWithImpossibleValuesIsNotSaved(t *testing.T) {
	m := newModule(t)
	for name, body := range map[string]string{
		"no name":        `{"id":"` + uuid.NewString() + `","name":"  ","unit_cents":100}`,
		"long name":      `{"id":"` + uuid.NewString() + `","name":"` + strings.Repeat("ñ", 61) + `","unit_cents":100}`,
		"negative price": `{"id":"` + uuid.NewString() + `","name":"Pan","unit_cents":-1}`,
		"price too high": `{"id":"` + uuid.NewString() + `","name":"Pan","unit_cents":2000001}`,
		"no id":          `{"name":"Pan","unit_cents":100}`,
	} {
		if w := m.do("POST", "/panel/productos", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestAnotherStoreCannotSeeOrChangeTheStore(t *testing.T) {
	m := newModule(t)
	m.do("PUT", "/panel/tienda", `{"lat":20.5888,"lng":-100.3899,"delivery_cents":4000,"radius_m":3000}`)
	id := uuid.NewString()
	m.do("POST", "/panel/productos", `{"id":"`+id+`","name":"Pan","unit_cents":500,"available":true}`)

	other := sale.Merchant{InstallID: uuid.New()}
	m.core.SignIn(&other)
	if got := m.store(t); got.Store != nil || len(got.Products) != 0 {
		t.Errorf("another store sees %+v", got)
	}
	if w := m.do("PUT", "/panel/productos/"+id, `{"name":"Pan","unit_cents":1,"available":true}`); w.Code != http.StatusNotFound {
		t.Errorf("changed: %d %s", w.Code, w.Body)
	}
	if w := m.do("DELETE", "/panel/productos/"+id, ""); w.Code != http.StatusNotFound {
		t.Errorf("deleted: %d %s", w.Code, w.Body)
	}
	// Reusing the id from another store is not taking the product.
	if w := m.do("POST", "/panel/productos", `{"id":"`+id+`","name":"Pan","unit_cents":1}`); w.Code == http.StatusCreated {
		t.Errorf("reused the id: %d %s", w.Code, w.Body)
	}

	m.core.SignIn(&m.merchant)
	if got := m.store(t).Products; len(got) != 1 || got[0].UnitCents != 500 {
		t.Errorf("the owner's product changed: %+v", got)
	}
}

func TestTheOwnersFormStartsFromTheCatalogAndTheFee(t *testing.T) {
	m := newModule(t)
	m.create(t, m.moto1.Point.ID) // Coca 600 at $22, Pan at $45, delivery $30
	m.do("PUT", "/panel/tienda", `{"lat":20.5888,"lng":-100.3899,"delivery_cents":4000,"radius_m":3000}`)
	m.do("POST", "/panel/productos", `{"id":"`+uuid.NewString()+`","name":"pan","unit_cents":500,"available":true}`)
	got := decode[struct {
		Products      []mandado.Suggestion
		DeliveryCents int64 `json:"delivery_cents"`
	}](t, m.do("GET", "/panel/pedidos", ""))
	if got.DeliveryCents != 4000 || len(got.Products) != 2 || got.Products[0].Name != "Coca 600" ||
		got.Products[1].Name != "pan" || got.Products[1].UnitCents != 500 {
		t.Errorf("%+v", got)
	}
}

func TestATileNeedsAValidTicket(t *testing.T) {
	m := newModule(t)
	ticket := m.ticket(t)
	if ticket == "" {
		t.Fatal("no ticket")
	}
	w := m.do("GET", "/mapa/3/2/1?t="+ticket, "")
	if w.Code != http.StatusOK || w.Body.String() != "\x89PNG tile" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("%d %q %v", w.Code, w.Body, w.Header())
	}
	asked := m.tiles.requests()
	if len(asked) != 1 || asked[0] != "/styles/v1/mapbox/streets-v12/tiles/512/3/2/1?access_token="+mapboxToken {
		t.Errorf("asked Mapbox %v", asked)
	}
	for name, path := range map[string]string{
		"no ticket":       "/mapa/3/2/1",
		"changed ticket":  "/mapa/3/2/1?t=" + ticket[:len(ticket)-2] + flip(ticket[len(ticket)-2:]),
		"made-up ticket":  "/mapa/3/2/1?t=" + uuid.NewString() + ".99999999999.abc",
		"empty signature": "/mapa/3/2/1?t=" + strings.SplitAfterN(ticket, ".", 3)[0] + strings.SplitAfterN(ticket, ".", 3)[1],
	} {
		if w := m.do("GET", path, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if len(m.tiles.requests()) != 1 {
		t.Errorf("Mapbox was asked without a ticket: %v", m.tiles.requests())
	}
}

// flip changes every character, so the result never equals what it got.
func flip(text string) string {
	return strings.Map(func(r rune) rune {
		if r == 'A' {
			return 'B'
		}
		return 'A'
	}, text)
}

func TestATileOutsideTheWorldIsRefused(t *testing.T) {
	m := newModule(t)
	ticket := m.ticket(t)
	for _, tile := range []string{"20/0/0", "-1/0/0", "2/4/0", "2/0/4", "2/-1/0", "a/0/0", "3/1/1.png"} {
		if w := m.do("GET", "/mapa/"+tile+"?t="+ticket, ""); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", tile, w.Code)
		}
	}
	if len(m.tiles.requests()) != 0 {
		t.Errorf("asked Mapbox %v", m.tiles.requests())
	}
}

func TestATileTooLargeIsNotServedCut(t *testing.T) {
	m := newModule(t)
	m.tiles.mu.Lock()
	m.tiles.big = true
	m.tiles.mu.Unlock()
	if w := m.do("GET", "/mapa/3/2/1?t="+m.ticket(t), ""); w.Code != http.StatusBadGateway || w.Header().Get("Content-Type") == "image/png" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
}

func TestTheMapboxTokenNeverShows(t *testing.T) {
	m := newModule(t)
	ticket := m.ticket(t)
	m.tiles.refuse()
	failed := m.do("GET", "/mapa/3/2/1?t="+ticket, "")
	m.tiles.Close()
	down := m.do("GET", "/mapa/3/2/1?t="+ticket, "")
	for name, w := range map[string]*httptest.ResponseRecorder{"Mapbox refused": failed, "Mapbox down": down} {
		if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), mapboxToken) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if strings.Contains(ticket, mapboxToken) || !strings.Contains(m.logs.String(), "map tile") ||
		strings.Contains(m.logs.String(), mapboxToken) {
		t.Errorf("logs: %s", m.logs)
	}
}

func TestWithoutAMapboxTokenThereIsNoTicket(t *testing.T) {
	m := newModule(t)
	m.orders = mandado.New(m.db, m.core.Client(t, "mandado"), sale.Origins{Merchant: "https://negocio.example"},
		slog.New(slog.DiscardHandler), mandado.Maps{})
	m.routes = http.NewServeMux()
	m.orders.Routes(m.routes)
	if got := m.ticket(t); got != "" {
		t.Errorf("ticket %q", got)
	}
	if w := m.do("GET", "/mapa/3/2/1?t=x", ""); w.Code != http.StatusForbidden {
		t.Errorf("%d", w.Code)
	}
}

func TestStoreScreensNeedTheOwnerPass(t *testing.T) {
	m := newModule(t)
	m.core.SignIn(nil)
	m.core.SignInTeam(&m.moto1)
	for _, call := range [][2]string{{"GET", "/panel/tienda"}, {"PUT", "/panel/tienda"}, {"GET", "/panel/mapa"}, {"POST", "/panel/productos"}} {
		if w := m.do(call[0], call[1], `{}`); w.Code < 400 {
			t.Errorf("%s %s with a team pass: %d", call[0], call[1], w.Code)
		}
	}
}
