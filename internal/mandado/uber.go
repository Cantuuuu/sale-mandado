package mandado

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"modulo/kit/sale"
)

// uberLink opens Uber with the customer's point as the destination, in the format the store asked for: the brackets
// stay as they are, only the values are encoded.
func uberLink(o Order) string {
	if o.Lat == nil || o.Lng == nil || o.Forgotten {
		return ""
	}
	nickname := o.Recipient
	if nickname == "" {
		nickname = fmt.Sprintf("Pedido %d", o.Folio)
	}
	return "https://m.uber.com/ul/?action=setPickup&pickup=my_location" +
		"&dropoff[latitude]=" + strconv.FormatFloat(*o.Lat, 'f', -1, 64) +
		"&dropoff[longitude]=" + strconv.FormatFloat(*o.Lng, 'f', -1, 64) +
		"&dropoff[nickname]=" + escape(nickname) +
		"&dropoff[formatted_address]=" + escape(o.Address)
}

// escape writes spaces as %20, like the store's example link.
func escape(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

// detail is one order with both points, the distance and, while it can still go by Uber, the link and its QR.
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
	st, err := s.StoreOf(r.Context(), m.InstallID)
	if err != nil {
		s.fail(w, err)
		return
	}
	link := uberLink(o)
	var meters *float64
	if st != nil && link != "" {
		d := distanceMeters(st.Lat, st.Lng, *o.Lat, *o.Lng)
		meters = &d
	}
	var rows []string
	if link != "" {
		if rows, err = qrRows(link); err != nil {
			s.fail(w, err)
			return
		}
	}
	sale.Reply(w, http.StatusOK, map[string]any{"order": o, "store": st, "distance_m": meters, "link": link, "qr": rows})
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
