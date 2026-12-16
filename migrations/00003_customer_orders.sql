-- +goose Up
-- Where the store is, what it charges to deliver and how far it goes: the customer screen needs all three.
CREATE TABLE stores (
    install_id uuid PRIMARY KEY,
    lat double precision NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng double precision NOT NULL CHECK (lng BETWEEN -180 AND 180),
    delivery_cents bigint NOT NULL CHECK (delivery_cents >= 0),
    radius_m integer NOT NULL CHECK (radius_m > 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The catalog the customer orders from; the owner's form starts from it too.
CREATE TABLE products (
    id uuid PRIMARY KEY,
    install_id uuid NOT NULL,
    name text NOT NULL,
    unit_cents bigint NOT NULL CHECK (unit_cents >= 0),
    available boolean NOT NULL DEFAULT true
);
CREATE UNIQUE INDEX products_by_name ON products (install_id, lower(name));

-- A customer's order waits for a delivery person (point_id NULL) and stays hidden until SALE confirms the payment.
-- lat and lng are personal data, forgotten with the address.
ALTER TABLE orders
    ALTER COLUMN point_id DROP NOT NULL,
    ADD COLUMN origin text NOT NULL DEFAULT 'owner' CHECK (origin IN ('owner', 'customer')),
    ADD COLUMN pending_payment boolean NOT NULL DEFAULT false,
    ADD COLUMN lat double precision CHECK (lat BETWEEN -90 AND 90),
    ADD COLUMN lng double precision CHECK (lng BETWEEN -180 AND 180),
    ADD COLUMN uber_at timestamptz,
    -- The QR the customer ordered from: where the order came from, not who takes it.
    ADD COLUMN qr_point_id uuid;

-- +goose Down
-- Customer orders have no delivery person to fall back to: going back would lose them.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM orders WHERE point_id IS NULL) THEN
        RAISE EXCEPTION 'customer orders exist: going back would delete them';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE orders
    DROP COLUMN qr_point_id, DROP COLUMN uber_at, DROP COLUMN lng, DROP COLUMN lat,
    DROP COLUMN pending_payment, DROP COLUMN origin;
ALTER TABLE orders ALTER COLUMN point_id SET NOT NULL;
DROP TABLE products;
DROP TABLE stores;
