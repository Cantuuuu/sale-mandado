package mandado

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Maps configures the map. The screens can't reach Mapbox, so its tiles pass through this server.
type Maps struct {
	// URL is Mapbox, or a stand-in in tests.
	URL   string
	Token string
	// Secret signs the map tickets. The module's SALE secret: every copy of the server accepts every ticket.
	Secret string
}

const (
	ticketTTL    = 20 * time.Minute
	maxZoom      = 19
	tileTimeout  = 5 * time.Second
	maxTileBytes = 2 << 20
)

type mapProxy struct {
	url, token string
	key        []byte
	client     *http.Client
}

func newMapProxy(maps Maps) mapProxy {
	key := hmac.New(sha256.New, []byte(maps.Secret))
	key.Write([]byte("mandado map tickets"))
	proxy := mapProxy{url: strings.TrimSuffix(maps.URL, "/"), token: maps.Token, key: key.Sum(nil), client: &http.Client{}}
	if maps.Secret == "" {
		// Without a secret the key would be guessable: a random one, per process.
		proxy.key = make([]byte, 32)
		_, _ = rand.Read(proxy.key)
	}
	return proxy
}

func (p mapProxy) configured() bool { return p.token != "" && p.url != "" }

// ticket lets a screen that SALE already checked fetch tiles for a while, without asking SALE for each one.
func (p mapProxy) ticket(install uuid.UUID, now time.Time) string {
	if !p.configured() {
		return ""
	}
	payload := install.String() + "." + strconv.FormatInt(now.Add(ticketTTL).Unix(), 10)
	return payload + "." + p.sign(payload)
}

func (p mapProxy) sign(payload string) string {
	mac := hmac.New(sha256.New, p.key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (p mapProxy) valid(ticket string, now time.Time) bool {
	install, rest, _ := strings.Cut(ticket, ".")
	expiry, signature, _ := strings.Cut(rest, ".")
	until, err := strconv.ParseInt(expiry, 10, 64)
	if !p.configured() || uuid.Validate(install) != nil || err != nil || now.Unix() >= until {
		return false
	}
	return hmac.Equal([]byte(signature), []byte(p.sign(install+"."+expiry)))
}

// tile copies one Mapbox tile. The token goes only in the request to Mapbox, never in answers or logs.
func (p mapProxy) tile(ctx context.Context, w http.ResponseWriter, z, x, y int) error {
	ctx, cancel := context.WithTimeout(ctx, tileTimeout)
	defer cancel()
	address := fmt.Sprintf("%s/styles/v1/mapbox/streets-v12/tiles/512/%d/%d/%d?access_token=%s", p.url, z, x, y, url.QueryEscape(p.token))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		var failed *url.Error
		if errors.As(err, &failed) {
			// url.Error repeats the address, token included.
			err = failed.Err
		}
		return fmt.Errorf("ask Mapbox: %w", err)
	}
	defer resp.Body.Close()
	kind := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(kind, "image/") {
		return fmt.Errorf("mapbox answered %d %s", resp.StatusCode, kind)
	}
	// Read whole before answering: a cut tile must be an error, not a broken image.
	tile, err := io.ReadAll(io.LimitReader(resp.Body, maxTileBytes+1))
	if err != nil {
		return fmt.Errorf("read tile: %w", err)
	}
	if len(tile) > maxTileBytes {
		return errors.New("mapbox tile too large")
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(tile)
	return nil
}

// tileAt reads z/x/y and refuses tiles that don't exist, so Mapbox is never asked for them.
func tileAt(r *http.Request) (z, x, y int, ok bool) {
	z, errZ := strconv.Atoi(r.PathValue("z"))
	x, errX := strconv.Atoi(r.PathValue("x"))
	y, errY := strconv.Atoi(r.PathValue("y"))
	if errZ != nil || errX != nil || errY != nil || z < 0 || z > maxZoom {
		return 0, 0, 0, false
	}
	side := 1 << z
	return z, x, y, x >= 0 && x < side && y >= 0 && y < side
}
