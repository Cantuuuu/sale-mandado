-- +goose Up
-- A delivery person is a SALE QR of the store: the module learns it when Mandado opens on it in SALE Cobros.
CREATE TABLE couriers (
    install_id uuid NOT NULL,
    point_id uuid NOT NULL,
    name text NOT NULL,
    PRIMARY KEY (install_id, point_id)
);

-- recipient, address, reference and note are personal data: forgotten_at marks when they were blanked.
CREATE TABLE orders (
    id uuid PRIMARY KEY,
    install_id uuid NOT NULL,
    folio integer NOT NULL CHECK (folio > 0),
    point_id uuid NOT NULL,
    recipient text NOT NULL DEFAULT '',
    address text NOT NULL DEFAULT '',
    reference text NOT NULL DEFAULT '',
    note text NOT NULL DEFAULT '',
    lines jsonb NOT NULL,
    delivery_cents bigint NOT NULL CHECK (delivery_cents >= 0),
    total_cents bigint NOT NULL CHECK (total_cents > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    out_at timestamptz,
    out_by text,
    delivered_at timestamptz,
    delivered_by text,
    returned_at timestamptz,
    returned_by text,
    cancelled_at timestamptz,
    payment_id uuid UNIQUE,
    paid_at timestamptz,
    -- Payments of other proposals for the same order: the store owes them back.
    extra_payments integer NOT NULL DEFAULT 0,
    closed_outside_at timestamptz,
    forgotten_at timestamptz,
    UNIQUE (install_id, folio),
    CHECK ((payment_id IS NULL) = (paid_at IS NULL))
);
CREATE INDEX orders_by_point ON orders (install_id, point_id, created_at DESC);
CREATE INDEX orders_to_forget ON orders (coalesce(delivered_at, cancelled_at)) WHERE forgotten_at IS NULL;

-- +goose Down
DROP TABLE orders;
DROP TABLE couriers;
