// Package mandado lets a store send an order with one of its delivery people, see it delivered and get it paid at the door.
package mandado

import (
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"modulo/kit/sale"
)

const (
	// storeTime is the time zone of "today" in every list; PostgreSQL resolves it, so the image needs no zone files.
	storeTime = "America/Mexico_City"
	// ForgetAfterDays is how long personal data stays once an order is closed: the privacy notice and the manifest promise it.
	ForgetAfterDays = 30
	// suggestFromDays keeps the product suggestions to what the store sells now, and the query small.
	suggestFromDays = 90

	maxLines        = 40
	maxQuantity     = 999
	maxUnitCents    = 2_000_000
	maxTotalCents   = 2_000_000
	maxNameLen      = 60
	maxRecipientLen = 40
	maxAddressLen   = 200
	maxReferenceLen = 200
	maxNoteLen      = 200
)

var (
	ErrInvalidOrder   = errors.New("invalid order")
	ErrUnknownCourier = errors.New("not a delivery person of this store")
	ErrNotFound       = errors.New("order not found")
	ErrClosed         = errors.New("order can no longer change")
	ErrAlreadyPaid    = errors.New("order already paid")
)

type Service struct {
	db      *pgxpool.Pool
	sale    *sale.Client
	origins sale.Origins
	log     *slog.Logger
	maps    mapProxy
}

func New(db *pgxpool.Pool, client *sale.Client, origins sale.Origins, log *slog.Logger, maps Maps) *Service {
	return &Service{db: db, sale: client, origins: origins, log: log, maps: newMapProxy(maps)}
}

// sameDay compares a timestamptz column with today, store time.
func sameDay(column string) string {
	return `(` + column + ` AT TIME ZONE '` + storeTime + `')::date = (now() AT TIME ZONE '` + storeTime + `')::date`
}
