package mandado

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	maxRadiusM  = 50_000
	maxProducts = 300
)

var (
	ErrInvalidStore     = errors.New("invalid store settings")
	ErrInvalidProduct   = errors.New("invalid product")
	ErrDuplicateProduct = errors.New("the store already has a product with that name")
	ErrTooManyProducts  = errors.New("too many products")
	ErrUnknownProduct   = errors.New("product not found")
)

// Store is where the store is, its fixed delivery fee and how far it delivers.
type Store struct {
	Lat           float64 `json:"lat"`
	Lng           float64 `json:"lng"`
	DeliveryCents int64   `json:"delivery_cents"`
	RadiusM       int     `json:"radius_m"`
}

// Product is one item of the catalog the customer orders from.
type Product struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	UnitCents int64     `json:"unit_cents"`
	Available bool      `json:"available"`
}

func (st Store) valid() bool {
	return st.Lat >= -90 && st.Lat <= 90 && st.Lng >= -180 && st.Lng <= 180 &&
		st.DeliveryCents >= 0 && st.DeliveryCents <= maxTotalCents && st.RadiusM > 0 && st.RadiusM <= maxRadiusM
}

func (p *Product) normalize() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.ID == uuid.Nil || p.Name == "" || !fits(p.Name, maxNameLen) || p.UnitCents < 0 || p.UnitCents > maxUnitCents {
		return ErrInvalidProduct
	}
	return nil
}

// StoreOf is nil until the owner marks the store on the map.
func (s *Service) StoreOf(ctx context.Context, install uuid.UUID) (*Store, error) {
	return storeOf(ctx, s.db, install)
}

func storeOf(ctx context.Context, db querier, install uuid.UUID) (*Store, error) {
	var st Store
	err := db.QueryRow(ctx, `SELECT lat, lng, delivery_cents, radius_m FROM stores WHERE install_id = $1`, install).
		Scan(&st.Lat, &st.Lng, &st.DeliveryCents, &st.RadiusM)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read store: %w", err)
	}
	return &st, nil
}

func (s *Service) SaveStore(ctx context.Context, install uuid.UUID, st Store) error {
	if !st.valid() {
		return ErrInvalidStore
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO stores (install_id, lat, lng, delivery_cents, radius_m) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (install_id) DO UPDATE SET lat = $2, lng = $3, delivery_cents = $4, radius_m = $5, updated_at = now()`,
		install, st.Lat, st.Lng, st.DeliveryCents, st.RadiusM)
	if err != nil {
		return fmt.Errorf("save store: %w", err)
	}
	return nil
}

// Products is the whole catalog, by name.
func (s *Service) Products(ctx context.Context, install uuid.UUID) ([]Product, error) {
	return productsOf(ctx, s.db, install)
}

type catalogReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func productsOf(ctx context.Context, db catalogReader, install uuid.UUID) ([]Product, error) {
	rows, err := db.Query(ctx, `SELECT id, name, unit_cents, available FROM products WHERE install_id = $1 ORDER BY lower(name)`, install)
	if err != nil {
		return nil, fmt.Errorf("read products: %w", err)
	}
	products, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Product])
	if err != nil {
		return nil, fmt.Errorf("read products: %w", err)
	}
	return products, nil
}

// AddProduct saves a product once: the screen sends its id, so a retry after a lost answer gets the same one.
func (s *Service) AddProduct(ctx context.Context, install uuid.UUID, p Product) (Product, error) {
	if err := p.normalize(); err != nil {
		return Product{}, err
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Two products added at once must not both fit under the limit.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 1))`, install); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO products (id, install_id, name, unit_cents, available)
			SELECT $1, $2, $3, $4, $5 WHERE (SELECT count(*) FROM products WHERE install_id = $2) < $6
			ON CONFLICT DO NOTHING`, p.ID, install, p.Name, p.UnitCents, p.Available, maxProducts)
		return err
	})
	if err != nil {
		return Product{}, fmt.Errorf("save product: %w", err)
	}
	var saved Product
	var sameName, full bool
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(p.id, $2), coalesce(p.name, ''), coalesce(p.unit_cents, 0), coalesce(p.available, false),
			EXISTS (SELECT 1 FROM products WHERE install_id = $1 AND lower(name) = lower($3)),
			(SELECT count(*) FROM products WHERE install_id = $1) >= $4
		FROM (SELECT 1) one LEFT JOIN products p ON p.install_id = $1 AND p.id = $2`,
		install, p.ID, p.Name, maxProducts).Scan(&saved.ID, &saved.Name, &saved.UnitCents, &saved.Available, &sameName, &full)
	switch {
	case err != nil:
		return Product{}, fmt.Errorf("read product: %w", err)
	case saved.Name != "":
		return saved, nil
	case sameName:
		return Product{}, ErrDuplicateProduct
	case full:
		return Product{}, ErrTooManyProducts
	}
	// The id belongs to another store.
	return Product{}, ErrInvalidProduct
}

func (s *Service) ChangeProduct(ctx context.Context, install uuid.UUID, p Product) error {
	if err := p.normalize(); err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE products SET name = $3, unit_cents = $4, available = $5 WHERE install_id = $1 AND id = $2`,
		install, p.ID, p.Name, p.UnitCents, p.Available)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return ErrDuplicateProduct
	case err != nil:
		return fmt.Errorf("change product: %w", err)
	case tag.RowsAffected() == 0:
		return ErrUnknownProduct
	}
	return nil
}

func (s *Service) RemoveProduct(ctx context.Context, install, id uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM products WHERE install_id = $1 AND id = $2`, install, id)
	if err != nil {
		return fmt.Errorf("remove product: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownProduct
	}
	return nil
}
