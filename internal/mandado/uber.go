package mandado

import (
	"fmt"
	"modulo/kit/sale"
	"net/http"
	"net/url"
	"strconv"
)

func uberLink(o Order) string {
	if o.Lat == nil || o.Lng == nil || o.Forgotten {
		return ""
	}
	nickname := o.Recipient
	if nickname == "" {
		nickname = fmt.Sprintf("Pedido %d", o.Folio)
	}
	q := url.Values{}
	q.Set("dropoff[latitude]", strconv.FormatFloat(*o.Lat, 'f', -1, 64))
	q.Set("dropoff[longitude]", strconv.FormatFloat(*o.Lng, 'f', -1, 64))
	q.Set("dropoff[nickname]", nickname)
	q.Set("dropoff[formatted_address]", o.Address)
	return "https://m.uber.com/ul/?action=setPickup&pickup=my_location&" + q.Encode()
}

func (s *Service) detail(w http.ResponseWriter, r *http.Request, m sale.Merchant) {
	id, ok := orderID(w, r)
	if !ok {
		return
	}
	o, err := s.find(r.Context(), m.InstallID, id)
	if s.replyKnown(w, err) {
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	link := uberLink(o)
	w.Header().Set("Cache-Control", "no-store")
	if r.Pattern == "GET /panel/pedidos/{id}/uber.png" {
		if link == "" {
			s.replyKnown(w, ErrNotFound)
			return
		}
		png, err := encodeQR(link)
		if err != nil {
			s.fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
		return
	}
	st, err := s.StoreOf(r.Context(), m.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	var meters *float64
	if st != nil && link != "" {
		d := distanceMeters(st.Lat, st.Lng, *o.Lat, *o.Lng)
		meters = &d
	}
	sale.Reply(w, 200, map[string]any{"order": o, "store": st, "distance_m": meters, "link": link})
}

func (s *Service) dispatchUber(w http.ResponseWriter, r *http.Request, m sale.Merchant) {
	id, ok := orderID(w, r)
	if !ok {
		return
	}
	s.replyChange(w, s.change(r.Context(), m.InstallID, id, `UPDATE orders SET uber_at=now(), point_id=NULL, out_at=now(), returned_at=NULL, returned_by=NULL
 WHERE install_id=$1 AND id=$2 AND NOT pending_payment AND lat IS NOT NULL AND lng IS NOT NULL
 AND cancelled_at IS NULL AND delivered_at IS NULL AND out_at IS NULL AND uber_at IS NULL`))
}

func (s *Service) deliverUber(w http.ResponseWriter, r *http.Request, m sale.Merchant) {
	id, ok := orderID(w, r)
	if !ok {
		return
	}
	s.replyChange(w, s.change(r.Context(), m.InstallID, id, `UPDATE orders SET delivered_at=now()
 WHERE install_id=$1 AND id=$2 AND NOT pending_payment AND uber_at IS NOT NULL
 AND cancelled_at IS NULL AND delivered_at IS NULL`))
}
