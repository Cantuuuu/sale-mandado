package mandado_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"modulo/kit/sale"
)

func TestUberDelivery(t *testing.T) {
	m := newModule(t)
	o := m.create(t, m.moto1.Point.ID)
	if _, err := m.db.Exec(t.Context(), `UPDATE orders SET lat=20.59,lng=-100.39,address='Cañón #2 & 3' WHERE id=$1`, o.ID); err != nil {
		t.Fatal(err)
	}
	m.pay(t, o, "uber-paid")
	path := "/panel/pedidos/" + o.ID.String()
	m.core.SignIn(&sale.Merchant{InstallID: uuid.New()})
	for _, suffix := range []string{"", "/uber", "/entregado"} {
		method := "GET"
		if suffix == "/uber" || suffix == "/entregado" {
			method = "POST"
		}
		if w := m.do(method, path+suffix, ""); w.Code != 404 {
			t.Errorf("other store %s: %d", suffix, w.Code)
		}
	}
	m.core.SignIn(&m.merchant)
	detail := decode[struct {
		Link string
		QR   []string
	}](t, m.do("GET", path, ""))
	u, err := url.Parse(detail.Link)
	if err != nil || u.Host != "m.uber.com" || u.Query().Get("dropoff[formatted_address]") != "Cañón #2 & 3" || u.Query().Get("dropoff[nickname]") != "Doña Lupe" {
		t.Fatal(detail.Link)
	}
	// The format the store asked for: brackets as they are, values encoded.
	if !strings.HasPrefix(detail.Link, "https://m.uber.com/ul/?action=setPickup&pickup=my_location&dropoff[latitude]=20.59&dropoff[longitude]=-100.39&dropoff[nickname]=Do%C3%B1a%20Lupe&dropoff[formatted_address]=Ca%C3%B1%C3%B3n%20%232%20%26%203") {
		t.Errorf("link %s", detail.Link)
	}
	if len(detail.QR) < 21 || len(detail.QR[0]) != len(detail.QR) {
		t.Errorf("QR of %d rows", len(detail.QR))
	}
	if m.do("POST", path+"/entregado", "").Code != 409 {
		t.Fatal("premature delivery")
	}
	if m.do("POST", path+"/uber", "").Code != 204 {
		t.Fatal("dispatch")
	}
	if len(m.courierOrders(t, m.moto1)) != 0 {
		t.Fatal("still assigned")
	}
	if m.do("POST", path+"/entregado", "").Code != 204 {
		t.Fatal("delivery")
	}
}
